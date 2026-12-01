package api

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"zeta/server/builds"
	"zeta/server/config"
	"zeta/server/internal/store"
)

type Settings struct {
	Username        string
	PasswordHash    []byte
	JWTSecret       []byte
	SigningKey      ed25519.PrivateKey
	BuildStore      store.BuildStore
	GitHub          GitHub
	GitHubRef       string
	DistributionURL string
	DistributionKey string
}

type GitHub interface {
	Dispatch(context.Context, string, string, builds.BuildInputs) (int64, error)
	GetRun(context.Context, int64) (builds.Run, error)
}

type API struct {
	store    store.Store
	settings Settings
	limiter  loginLimiter
}

type loginEntry struct {
	start time.Time
	count int
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]loginEntry
}

func (l *loginLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.entries == nil {
		l.entries = make(map[string]loginEntry)
	}
	entry, exists := l.entries[ip]
	if !exists && len(l.entries) >= 4096 {
		for key, item := range l.entries {
			if now.Sub(item.start) >= time.Minute {
				delete(l.entries, key)
			}
		}
		if len(l.entries) >= 4096 {
			return false
		}
	}
	if !exists || now.Sub(entry.start) >= time.Minute {
		entry = loginEntry{start: now}
	}
	entry.count++
	l.entries[ip] = entry
	return entry.count <= 10
}

func New(s store.Store, settings Settings) (*gin.Engine, error) {
	if s == nil || settings.Username == "" || len(settings.JWTSecret) < 32 ||
		len(settings.SigningKey) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid API configuration")
	}
	if _, err := bcrypt.Cost(settings.PasswordHash); err != nil {
		return nil, errors.New("invalid administrator bcrypt hash")
	}
	if (settings.GitHub == nil) != (settings.BuildStore == nil) ||
		(settings.GitHub != nil && (settings.GitHubRef == "" || settings.DistributionURL == "" || settings.DistributionKey == "")) {
		return nil, errors.New("incomplete GitHub build configuration")
	}
	a := &API{store: s, settings: settings}
	r := gin.New()
	r.Use(gin.Recovery())
	if err := r.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	r.Use(func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		c.Next()
	})
	r.GET("/healthz", a.health)
	r.GET("/api/v1/apps/:id/config", a.publicConfig)
	r.POST("/api/auth/login", a.login)
	admin := r.Group("/api/admin", a.authenticate)
	admin.GET("/apps", a.list)
	admin.POST("/apps", a.create)
	admin.PUT("/apps/:id", a.update)
	admin.DELETE("/apps/:id", a.delete)
	admin.GET("/apps/:id/builds", a.listBuilds)
	admin.POST("/apps/:id/builds", a.createBuild)
	admin.GET("/apps/:id/builds/:buildID", a.getBuild)
	return r, nil
}

func fail(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": message})
}

func (a *API) internalError(c *gin.Context, err error) {
	log.Printf("API %s %s: %v", c.Request.Method, c.FullPath(), err)
	fail(c, http.StatusInternalServerError, "internal server error")
}

func (a *API) health(c *gin.Context) {
	if err := a.store.Ping(c.Request.Context()); err != nil {
		log.Printf("database health: %v", err)
		fail(c, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (a *API) login(c *gin.Context) {
	if !a.limiter.allow(c.ClientIP(), time.Now()) {
		fail(c, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, "invalid request")
		return
	}
	err := bcrypt.CompareHashAndPassword(a.settings.PasswordHash, []byte(body.Password))
	if err != nil || body.Username != a.settings.Username {
		fail(c, http.StatusUnauthorized, "invalid credentials")
		return
	}
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject: a.settings.Username, IssuedAt: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(12 * time.Hour)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.settings.JWTSecret)
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"token": token, "expiresAt": claims.ExpiresAt.Time})
}

func (a *API) authenticate(c *gin.Context) {
	value, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || value == "" {
		fail(c, http.StatusUnauthorized, "authentication required")
		return
	}
	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(value, claims, func(*jwt.Token) (any, error) {
		return a.settings.JWTSecret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !token.Valid || claims.Subject != a.settings.Username {
		fail(c, http.StatusUnauthorized, "invalid or expired token")
		return
	}
	c.Set("actor", claims.Subject)
	c.Next()
}

func enabledDomains(app store.App) []string {
	domains := make([]string, 0, len(app.Domains))
	for _, domain := range app.Domains {
		if domain.Enabled {
			domains = append(domains, domain.URL)
		}
	}
	return domains
}

func validateApp(app store.App) error {
	if !builds.ValidAppID(app.ID) || !utf8.ValidString(app.Name) ||
		strings.TrimSpace(app.Name) == "" || utf8.RuneCountInString(app.Name) > 80 ||
		strings.IndexFunc(app.Name, unicode.IsControl) >= 0 ||
		len(app.Domains) == 0 || len(app.Domains) > 30 {
		return errors.New("invalid app ID, name or domain count")
	}
	all := make([]string, 0, len(app.Domains))
	for _, domain := range app.Domains {
		if len(domain.URL) > 2048 {
			return errors.New("domain URL is too long")
		}
		all = append(all, domain.URL)
	}
	if len(enabledDomains(app)) == 0 {
		return errors.New("at least one domain must be enabled")
	}
	now := time.Now()
	return config.Validate(config.Payload{AppID: app.ID, Version: 1, ExpiresAt: now.Add(time.Hour), Domains: all}, now)
}

func (a *API) publicConfig(c *gin.Context) {
	app, err := a.store.Get(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		a.internalError(c, err)
		return
	}
	now := time.Now().UTC()
	signed, err := config.Sign(config.Payload{
		AppID: app.ID, Version: uint64(app.Version), ExpiresAt: now.Add(24 * time.Hour),
		Domains: enabledDomains(app),
	}, a.settings.SigningKey, now)
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, signed)
}

func (a *API) list(c *gin.Context) {
	apps, err := a.store.List(c.Request.Context())
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, apps)
}

func (a *API) create(c *gin.Context) {
	var app store.App
	if err := c.ShouldBindJSON(&app); err != nil || app.Version != 0 {
		fail(c, http.StatusBadRequest, "invalid request")
		return
	}
	if err := validateApp(app); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	result, err := a.store.Create(c.Request.Context(), app, c.GetString("actor"))
	if errors.Is(err, store.ErrConflict) {
		fail(c, http.StatusConflict, "app already exists")
		return
	}
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

func (a *API) update(c *gin.Context) {
	var app store.App
	if err := c.ShouldBindJSON(&app); err != nil || app.Version < 1 ||
		(app.ID != "" && app.ID != c.Param("id")) {
		fail(c, http.StatusBadRequest, "invalid request")
		return
	}
	app.ID = c.Param("id")
	if err := validateApp(app); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	result, err := a.store.Update(c.Request.Context(), app, c.GetString("actor"))
	if errors.Is(err, store.ErrConflict) {
		fail(c, http.StatusConflict, "app was changed or not found; reload and retry")
		return
	}
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *API) delete(c *gin.Context) {
	version, err := strconv.ParseInt(c.Query("version"), 10, 64)
	if err != nil || version < 1 || !builds.ValidAppID(c.Param("id")) {
		fail(c, http.StatusBadRequest, "valid app ID and version are required")
		return
	}
	err = a.store.Delete(c.Request.Context(), c.Param("id"), version, c.GetString("actor"))
	if errors.Is(err, store.ErrConflict) {
		fail(c, http.StatusConflict, "app was changed or not found; reload and retry")
		return
	}
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *API) buildConfigured(c *gin.Context) bool {
	if a.settings.GitHub == nil {
		fail(c, http.StatusServiceUnavailable, "GitHub builds are not configured")
		return false
	}
	return true
}

func (a *API) createBuild(c *gin.Context) {
	if !a.buildConfigured(c) {
		return
	}
	var body struct {
		Platform string `json:"platform"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || (body.Platform != "android" && body.Platform != "ios") {
		fail(c, http.StatusBadRequest, "platform must be android or ios")
		return
	}
	app, err := a.store.Get(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		a.internalError(c, err)
		return
	}
	domains := enabledDomains(app)
	if len(domains) == 0 {
		fail(c, http.StatusConflict, "app has no enabled domain")
		return
	}
	record, err := a.settings.BuildStore.CreateBuild(c.Request.Context(), app.ID, body.Platform, c.GetString("actor"))
	if err != nil {
		a.internalError(c, err)
		return
	}
	runID, err := a.settings.GitHub.Dispatch(c.Request.Context(), body.Platform+".yml", a.settings.GitHubRef, builds.BuildInputs{
		AppID: app.ID, AppName: app.Name, AppURL: domains[0],
		ConfigURL: a.settings.DistributionURL, ConfigPublicKey: a.settings.DistributionKey,
	})
	if err != nil {
		log.Printf("GitHub build dispatch record %d: %v", record.ID, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "dispatch failed or its result is unknown; check GitHub before retrying", "build": record})
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 10*time.Second)
	defer cancel()
	if err := a.settings.BuildStore.SetBuildRun(ctx, record.ID, runID); err != nil {
		log.Printf("save GitHub run %d for build %d: %v", runID, record.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build started but its run ID could not be saved; check GitHub before retrying", "runId": runID})
		return
	}
	record.RunID = &runID
	c.JSON(http.StatusCreated, record)
}

func (a *API) listBuilds(c *gin.Context) {
	if !a.buildConfigured(c) {
		return
	}
	result, err := a.settings.BuildStore.ListBuilds(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.internalError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}

func (a *API) getBuild(c *gin.Context) {
	if !a.buildConfigured(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("buildID"), 10, 64)
	if err != nil || id < 1 {
		fail(c, http.StatusBadRequest, "invalid build ID")
		return
	}
	records, err := a.settings.BuildStore.ListBuilds(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.internalError(c, err)
		return
	}
	for _, record := range records {
		if record.ID != id {
			continue
		}
		if record.RunID == nil {
			c.JSON(http.StatusOK, gin.H{"build": record, "run": nil})
			return
		}
		run, err := a.settings.GitHub.GetRun(c.Request.Context(), *record.RunID)
		if err != nil {
			log.Printf("GitHub run %d: %v", *record.RunID, err)
			fail(c, http.StatusBadGateway, "could not retrieve GitHub run status")
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"build": record, "run": run})
		return
	}
	fail(c, http.StatusNotFound, "build not found")
}
