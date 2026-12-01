package builds

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var appIdentifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(\.[A-Za-z][A-Za-z0-9]*)+$`)

func ValidAppID(value string) bool {
	return len(value) <= 255 && appIdentifier.MatchString(value)
}

type GitHub struct {
	client  *http.Client
	baseURL string
	owner   string
	repo    string
	token   string
}

type Run struct {
	ID         int64  `json:"id"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
}

type Access struct {
	Login           string
	Private         bool
	ActionsReadable bool
}

type BuildInputs struct {
	AppID           string
	AppName         string
	AppURL          string
	ConfigURL       string
	ConfigPublicKey string
}

func NewGitHub(owner, repo, token string) (*GitHub, error) {
	if !safeName.MatchString(owner) || !safeName.MatchString(repo) || token == "" {
		return nil, errors.New("GitHub repository and token are required")
	}
	return &GitHub{
		client: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		baseURL: "https://api.github.com",
		owner:   owner,
		repo:    repo,
		token:   token,
	}, nil
}

func (g *GitHub) request(ctx context.Context, method, path string, body any, result any) error {
	var content *bytes.Reader
	if body == nil {
		content = bytes.NewReader(nil)
	} else {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode GitHub request: %w", err)
		}
		content = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, content)
	if err != nil {
		return fmt.Errorf("create GitHub request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode GitHub response: %w", err)
	}
	return nil
}

func (g *GitHub) repoPath() string {
	return "/repos/" + url.PathEscape(g.owner) + "/" + url.PathEscape(g.repo)
}

// CheckAccess verifies a personal access token and whether it can access the
// repository's Actions runs. Public repository access does not prove a grant.
func (g *GitHub) CheckAccess(ctx context.Context) (Access, error) {
	var user struct {
		Login string `json:"login"`
	}
	if err := g.request(ctx, http.MethodGet, "/user", nil, &user); err != nil {
		return Access{}, fmt.Errorf("authenticate token: %w", err)
	}
	if user.Login == "" {
		return Access{}, errors.New("GitHub returned an invalid user")
	}

	var repo struct {
		Private *bool `json:"private"`
	}
	if err := g.request(ctx, http.MethodGet, g.repoPath(), nil, &repo); err != nil {
		return Access{}, fmt.Errorf("access repository: %w", err)
	}
	if repo.Private == nil {
		return Access{}, errors.New("GitHub returned an invalid repository")
	}

	var runs struct {
		TotalCount *int `json:"total_count"`
	}
	if err := g.request(ctx, http.MethodGet, g.repoPath()+"/actions/runs?per_page=1", nil, &runs); err != nil {
		return Access{}, fmt.Errorf("access Actions runs: %w", err)
	}
	if runs.TotalCount == nil {
		return Access{}, errors.New("GitHub returned an invalid Actions response")
	}
	return Access{Login: user.Login, Private: *repo.Private, ActionsReadable: true}, nil
}

func (g *GitHub) Dispatch(ctx context.Context, workflow, ref string, input BuildInputs) (int64, error) {
	u, err := url.Parse(input.AppURL)
	if !safeName.MatchString(workflow) || ref == "" || !ValidAppID(input.AppID) ||
		!utf8.ValidString(input.AppName) || strings.TrimSpace(input.AppName) == "" ||
		utf8.RuneCountInString(input.AppName) > 80 || strings.IndexFunc(input.AppName, unicode.IsControl) >= 0 ||
		err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.Contains(input.AppURL, `\`) || strings.IndexFunc(input.AppURL, unicode.IsSpace) >= 0 ||
		strings.IndexFunc(input.AppURL, unicode.IsControl) >= 0 {
		return 0, errors.New("invalid workflow, ref or app configuration")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return 0, errors.New("invalid app URL port")
		}
	}
	if err := validateConfig(input.ConfigURL, input.ConfigPublicKey); err != nil {
		return 0, err
	}
	body := struct {
		Ref              string            `json:"ref"`
		Inputs           map[string]string `json:"inputs"`
		ReturnRunDetails bool              `json:"return_run_details"`
	}{Ref: ref, Inputs: map[string]string{
		"app_id": input.AppID, "app_name": input.AppName, "app_url": input.AppURL,
		"config_url": input.ConfigURL, "config_public_key": input.ConfigPublicKey,
	}, ReturnRunDetails: true}
	var result struct {
		ID int64 `json:"workflow_run_id"`
	}
	path := g.repoPath() + "/actions/workflows/" + url.PathEscape(workflow) + "/dispatches"
	if err := g.request(ctx, http.MethodPost, path, body, &result); err != nil {
		return 0, err
	}
	if result.ID <= 0 {
		return 0, errors.New("GitHub did not return a workflow run ID")
	}
	return result.ID, nil
}

func validateConfig(configURL, publicKey string) error {
	if configURL == "" || publicKey == "" {
		return errors.New("distribution URL and public key are required")
	}
	u, err := url.Parse(configURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
		strings.Contains(configURL, `\`) || strings.IndexFunc(configURL, unicode.IsSpace) >= 0 {
		return errors.New("distribution URL must be an HTTPS origin")
	}
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("public key must be a base64 Ed25519 key")
	}
	return nil
}

func (g *GitHub) GetRun(ctx context.Context, runID int64) (Run, error) {
	if runID <= 0 {
		return Run{}, errors.New("invalid workflow run ID")
	}
	var result Run
	path := g.repoPath() + "/actions/runs/" + strconv.FormatInt(runID, 10)
	if err := g.request(ctx, http.MethodGet, path, nil, &result); err != nil {
		return Run{}, err
	}
	if result.ID != runID || result.Status == "" {
		return Run{}, errors.New("invalid GitHub workflow run response")
	}
	return result, nil
}
