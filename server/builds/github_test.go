package builds

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDispatchAndGetRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("authorization header missing")
		}
		switch r.URL.Path {
		case "/repos/owner/repo/actions/workflows/android.yml/dispatches":
			if r.Method != http.MethodPost {
				t.Error("unexpected dispatch method")
			}
			var body struct {
				Ref              string            `json:"ref"`
				Inputs           map[string]string `json:"inputs"`
				ReturnRunDetails bool              `json:"return_run_details"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Ref != "main" || body.Inputs["app_id"] != "com.example.app" || body.Inputs["app_name"] != "Example" || body.Inputs["app_url"] != "https://example.com" || body.Inputs["config_url"] != "https://dist.example" || body.Inputs["config_public_key"] == "" || !body.ReturnRunDetails {
				t.Errorf("unexpected dispatch body: %+v, %v", body, err)
			}
			_, _ = w.Write([]byte(`{"workflow_run_id":42}`))
		case "/repos/owner/repo/actions/runs/42":
			_, _ = w.Write([]byte(`{"id":42,"status":"completed","conclusion":"success"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewGitHub("owner", "repo", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	client.baseURL = server.URL
	id, err := client.Dispatch(context.Background(), "android.yml", "main", BuildInputs{AppID: "com.example.app", AppName: "Example", AppURL: "https://example.com",
		ConfigURL: "https://dist.example", ConfigPublicKey: base64.StdEncoding.EncodeToString(make([]byte, 32))})
	if err != nil || id != 42 {
		t.Fatalf("dispatch: id=%d err=%v", id, err)
	}
	run, err := client.GetRun(context.Background(), id)
	if err != nil || run.Status != "completed" || run.Conclusion != "success" {
		t.Fatalf("run: %+v err=%v", run, err)
	}
}

func TestDispatchRejectsInvalidInputAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret upstream message", http.StatusForbidden)
	}))
	defer server.Close()
	client, err := NewGitHub("owner", "repo", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	client.baseURL = server.URL
	input := BuildInputs{AppID: "com.example.app", AppName: "Example", AppURL: "https://example.com",
		ConfigURL: "https://dist.example", ConfigPublicKey: base64.StdEncoding.EncodeToString(make([]byte, 32))}
	for _, invalid := range []BuildInputs{
		{AppID: "bad", AppName: input.AppName, AppURL: input.AppURL, ConfigURL: input.ConfigURL, ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: " ", AppURL: input.AppURL, ConfigURL: input.ConfigURL, ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: strings.Repeat("a", 81), AppURL: input.AppURL, ConfigURL: input.ConfigURL, ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: input.AppName, AppURL: "http://example.com", ConfigURL: input.ConfigURL, ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: input.AppName, AppURL: "https://example.com:99999", ConfigURL: input.ConfigURL, ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: input.AppName, AppURL: input.AppURL, ConfigURL: "http://dist.example", ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: input.AppName, AppURL: input.AppURL, ConfigURL: "https://dist.example/path", ConfigPublicKey: input.ConfigPublicKey},
		{AppID: input.AppID, AppName: input.AppName, AppURL: input.AppURL, ConfigURL: input.ConfigURL, ConfigPublicKey: "bad"},
		{AppID: input.AppID, AppName: input.AppName, AppURL: input.AppURL, ConfigURL: input.ConfigURL, ConfigPublicKey: base64.StdEncoding.EncodeToString(make([]byte, 31))},
	} {
		if _, err := client.Dispatch(context.Background(), "android.yml", "main", invalid); err == nil || strings.Contains(err.Error(), "403") {
			t.Fatalf("invalid input reached GitHub: %+v, %v", invalid, err)
		}
	}
	if _, err := client.Dispatch(context.Background(), "../bad", "main", input); err == nil {
		t.Fatal("invalid workflow accepted")
	}
	if _, err := client.Dispatch(context.Background(), "android.yml", "main", input); err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "secret upstream message") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckAccess(t *testing.T) {
	for _, private := range []bool{true, false} {
		t.Run(map[bool]string{true: "private", false: "public"}[private], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("authorization header missing")
				}
				if r.Method != http.MethodGet {
					t.Errorf("unexpected method %s", r.Method)
				}
				switch r.URL.Path {
				case "/user":
					_, _ = w.Write([]byte(`{"login":"tester"}`))
				case "/repos/owner/repo":
					_ = json.NewEncoder(w).Encode(map[string]bool{"private": private})
				case "/repos/owner/repo/actions/runs":
					if r.URL.Query().Get("per_page") != "1" {
						t.Error("expected a single result")
					}
					_, _ = w.Write([]byte(`{"total_count":0,"workflow_runs":[]}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, err := NewGitHub("owner", "repo", "test-token")
			if err != nil {
				t.Fatal(err)
			}
			client.baseURL = server.URL
			got, err := client.CheckAccess(context.Background())
			if err != nil || got.Login != "tester" || got.Private != private || !got.ActionsReadable {
				t.Fatalf("access: %+v, error: %v", got, err)
			}
		})
	}
}

func TestCheckAccessFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		failedPath string
		status     int
		want       string
	}{
		{"invalid token", "/user", http.StatusUnauthorized, "authenticate token"},
		{"inaccessible repository", "/repos/owner/repo", http.StatusNotFound, "access repository"},
		{"actions forbidden", "/repos/owner/repo/actions/runs", http.StatusForbidden, "access Actions runs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.failedPath {
					http.Error(w, "upstream details", tc.status)
					return
				}
				switch r.URL.Path {
				case "/user":
					_, _ = w.Write([]byte(`{"login":"tester"}`))
				case "/repos/owner/repo":
					_, _ = w.Write([]byte(`{"private":true}`))
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, err := NewGitHub("owner", "repo", "test-token")
			if err != nil {
				t.Fatal(err)
			}
			client.baseURL = server.URL
			_, err = client.CheckAccess(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "upstream details") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
