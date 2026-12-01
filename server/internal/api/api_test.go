package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"zeta/server/builds"
	"zeta/server/config"
	"zeta/server/internal/store"
)

type fakeStore struct {
	apps    map[string]store.App
	deleted map[string]bool
	audit   []string
}

type fakeBuildStore struct {
	records []store.Build
}

func (s *fakeBuildStore) CreateBuild(_ context.Context, appID, platform, _ string) (store.Build, error) {
	record := store.Build{ID: int64(len(s.records) + 1), AppID: appID, Platform: platform, CreatedAt: time.Now()}
	s.records = append(s.records, record)
	return record, nil
}
func (s *fakeBuildStore) SetBuildRun(_ context.Context, id, runID int64) error {
	s.records[id-1].RunID = &runID
	return nil
}
func (s *fakeBuildStore) ListBuilds(_ context.Context, appID string) ([]store.Build, error) {
	result := []store.Build{}
	for _, record := range s.records {
		if record.AppID == appID {
			result = append(result, record)
		}
	}
	return result, nil
}

type fakeGitHub struct {
	input    builds.BuildInputs
	workflow string
	err      error
}

func (g *fakeGitHub) Dispatch(_ context.Context, workflow, _ string, input builds.BuildInputs) (int64, error) {
	g.input, g.workflow = input, workflow
	return 42, g.err
}
func (g *fakeGitHub) GetRun(_ context.Context, id int64) (builds.Run, error) {
	return builds.Run{ID: id, Status: "completed", Conclusion: "success"}, nil
}

func TestBuildLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	app := store.App{ID: "com.example.app", Name: "Example", Domains: []store.Domain{
		{URL: "https://disabled.example"}, {URL: "https://enabled.example", Enabled: true},
	}}
	db := &fakeStore{apps: map[string]store.App{app.ID: app}, deleted: map[string]bool{}}
	records, github := &fakeBuildStore{}, &fakeGitHub{}
	router, err := New(db, Settings{
		Username: "admin", PasswordHash: hash, JWTSecret: bytes.Repeat([]byte{7}, 32), SigningKey: key,
		BuildStore: records, GitHub: github, GitHubRef: "main",
		DistributionURL: "https://dist.example", DistributionKey: base64.StdEncoding.EncodeToString(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	path := "/api/admin/apps/com.example.app/builds"
	if got := request("POST", path, "", gin.H{"platform": "android"}).Code; got != http.StatusUnauthorized {
		t.Fatalf("unauthorized: %d", got)
	}
	login := request("POST", "/api/auth/login", "", gin.H{"username": "admin", "password": "password"})
	var auth struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil || auth.Token == "" {
		t.Fatalf("login: %s %v", login.Body, err)
	}
	if got := request("POST", path, auth.Token, gin.H{"platform": "other"}).Code; got != http.StatusBadRequest {
		t.Fatalf("invalid platform: %d", got)
	}
	rec := request("POST", path, auth.Token, gin.H{"platform": "android"})
	if rec.Code != http.StatusCreated || github.workflow != "android.yml" || github.input.AppURL != "https://enabled.example" || len(records.records) != 1 || *records.records[0].RunID != 42 {
		t.Fatalf("dispatch: %d %s %+v", rec.Code, rec.Body, github)
	}
	if github.input.ConfigURL != "https://dist.example" || github.input.ConfigPublicKey == "" {
		t.Fatalf("distribution configuration not forwarded: %+v", github.input)
	}
	rec = request("GET", path+"/1", auth.Token, nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"conclusion":"success"`)) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	if got := request("GET", "/api/admin/apps/com.other.app/builds/1", auth.Token, nil).Code; got != http.StatusNotFound {
		t.Fatalf("cross-app lookup: %d", got)
	}
	github.err = context.DeadlineExceeded
	rec = request("POST", path, auth.Token, gin.H{"platform": "ios"})
	if rec.Code != http.StatusBadGateway || len(records.records) != 2 || records.records[1].RunID != nil ||
		!bytes.Contains(rec.Body.Bytes(), []byte("check GitHub before retrying")) {
		t.Fatalf("ambiguous dispatch: %d %s", rec.Code, rec.Body)
	}
}

func (s *fakeStore) Ping(context.Context) error { return nil }
func (s *fakeStore) List(context.Context) ([]store.App, error) {
	result := []store.App{}
	for id, app := range s.apps {
		if !s.deleted[id] {
			result = append(result, app)
		}
	}
	return result, nil
}
func (s *fakeStore) Get(_ context.Context, id string) (store.App, error) {
	app, ok := s.apps[id]
	if !ok || s.deleted[id] {
		return store.App{}, store.ErrNotFound
	}
	return app, nil
}
func (s *fakeStore) Create(_ context.Context, app store.App, actor string) (store.App, error) {
	old, ok := s.apps[app.ID]
	if ok && !s.deleted[app.ID] {
		return store.App{}, store.ErrConflict
	}
	app.Version = 1
	if ok {
		app.Version = old.Version + 1
	}
	s.apps[app.ID] = app
	s.deleted[app.ID] = false
	s.audit = append(s.audit, actor+":create")
	return app, nil
}
func (s *fakeStore) Update(_ context.Context, app store.App, actor string) (store.App, error) {
	old, ok := s.apps[app.ID]
	if !ok || s.deleted[app.ID] || old.Version != app.Version {
		return store.App{}, store.ErrConflict
	}
	app.Version++
	s.apps[app.ID] = app
	s.audit = append(s.audit, actor+":update")
	return app, nil
}
func (s *fakeStore) Delete(_ context.Context, id string, version int64, actor string) error {
	app, ok := s.apps[id]
	if !ok || s.deleted[id] || app.Version != version {
		return store.ErrConflict
	}
	app.Version++
	s.apps[id] = app
	s.deleted[id] = true
	s.audit = append(s.audit, actor+":delete")
	return nil
}

func TestAppConfigLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	db := &fakeStore{apps: map[string]store.App{}, deleted: map[string]bool{}}
	router, err := New(db, Settings{
		Username: "admin", PasswordHash: hash, JWTSecret: bytes.Repeat([]byte{7}, 32), SigningKey: private,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	check := func(rec *httptest.ResponseRecorder, status int) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d, want %d; body %s", rec.Code, status, rec.Body.String())
		}
	}

	check(request(http.MethodGet, "/api/admin/apps", "", nil), http.StatusUnauthorized)
	check(request(http.MethodPost, "/api/auth/login", "", gin.H{"username": "admin", "password": "wrong"}), http.StatusUnauthorized)
	login := request(http.MethodPost, "/api/auth/login", "", gin.H{"username": "admin", "password": "test-password"})
	check(login, http.StatusOK)
	var auth struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil || auth.Token == "" {
		t.Fatalf("invalid login response: %v", err)
	}
	check(request(http.MethodGet, "/api/admin/apps", auth.Token+"tampered", nil), http.StatusUnauthorized)

	app := store.App{ID: "com.example.app", Name: "Example", Domains: []store.Domain{{URL: "https://first.example", Enabled: true}, {URL: "https://second.example", Enabled: false}}}
	bad := app
	bad.Domains = []store.Domain{{URL: "http://example.com", Enabled: true}}
	check(request(http.MethodPost, "/api/admin/apps", auth.Token, bad), http.StatusBadRequest)
	check(request(http.MethodPost, "/api/admin/apps", auth.Token, app), http.StatusCreated)
	check(request(http.MethodPost, "/api/admin/apps", auth.Token, app), http.StatusConflict)

	checkConfig := func(wantVersion uint64, wantURL string) {
		t.Helper()
		rec := request(http.MethodGet, "/api/v1/apps/com.example.app/config", "", nil)
		check(rec, http.StatusOK)
		var envelope config.Envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		payload, err := config.Verify(envelope, pub, "com.example.app", wantVersion, time.Now())
		if err != nil || payload.Version != wantVersion || len(payload.Domains) != 1 || payload.Domains[0] != wantURL {
			t.Fatalf("invalid configuration: %+v, %v", payload, err)
		}
	}
	checkConfig(1, "https://first.example")

	app.Version = 1
	app.Domains[0].Enabled = false
	app.Domains[1].Enabled = true
	check(request(http.MethodPut, "/api/admin/apps/com.example.app", auth.Token, app), http.StatusOK)
	checkConfig(2, "https://second.example")
	check(request(http.MethodPut, "/api/admin/apps/com.example.app", auth.Token, app), http.StatusConflict)
	app.Version = 2
	app.Domains[1].Enabled = false
	check(request(http.MethodPut, "/api/admin/apps/com.example.app", auth.Token, app), http.StatusBadRequest)
	check(request(http.MethodDelete, "/api/admin/apps/com.example.app?version=1", auth.Token, nil), http.StatusConflict)
	check(request(http.MethodDelete, "/api/admin/apps/com.example.app?version=2", auth.Token, nil), http.StatusNoContent)
	check(request(http.MethodGet, "/api/v1/apps/com.example.app/config", "", nil), http.StatusNotFound)
	app.Version = 0
	app.Domains[0].Enabled = true
	check(request(http.MethodPost, "/api/admin/apps", auth.Token, app), http.StatusCreated)
	checkConfig(4, "https://first.example")
	if len(db.audit) != 4 {
		t.Fatalf("expected four audited changes, got %v", db.audit)
	}
}
