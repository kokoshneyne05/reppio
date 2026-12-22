// Package storeadmin implements local GitHub Releases administration for appleseum-store repositories.
package storeadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/rawlog"
)

const (
	defGithubApiBaseUrl    = "https://api.github.com"
	githubApiVersion       = "2022-11-28"
	githubUserAgent        = "Appleseum-StoreAdmin"
	githubPerPage          = 100
	githubMaxPages         = 20
	githubMaxRedirects     = 10
	maxGithubMetaBytes     = 8_388_608
	maxGithubDownloadBytes = 67_108_864
	githubRequestTimeout   = 30 * time.Second
	githubUploadTimeout    = 30 * time.Minute
	uploadProgressInterval = 150 * time.Millisecond
)

type tokenAccess struct {
	Ok       bool
	CanWrite bool
	Login    string
	Error    string
}

type githubAsset struct {
	Id                 int64  `json:"id"`
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Url                string `json:"url"`
	BrowserDownloadUrl string `json:"browser_download_url"`
	ContentType        string `json:"content_type"`
}

type githubRelease struct {
	Id         int64         `json:"id"`
	TagName    string        `json:"tag_name"`
	Name       string        `json:"name"`
	Body       string        `json:"body"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	HtmlUrl    string        `json:"html_url"`
	UploadUrl  string        `json:"upload_url"`
	Assets     []githubAsset `json:"assets"`
}

type githubRepoPermissions struct {
	Admin    bool `json:"admin"`
	Maintain bool `json:"maintain"`
	Push     bool `json:"push"`
	Pull     bool `json:"pull"`
}

type githubRepoInfo struct {
	FullName    string                `json:"full_name"`
	Permissions githubRepoPermissions `json:"permissions"`
}

type githubUserInfo struct {
	Login string `json:"login"`
}

type githubClient struct {
	apiBaseUrl string
	http       *http.Client
}

func newGithubClient(apiBaseUrl string, base *http.Client) *githubClient {
	if apiBaseUrl == "" {
		apiBaseUrl = defGithubApiBaseUrl
	}
	apiBaseUrl = strings.TrimRight(apiBaseUrl, "/")

	var transport http.RoundTripper
	if base != nil && base.Transport != nil {
		transport = base.Transport
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= githubMaxRedirects {
				return errors.New("too many redirects")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return errors.New("unsupported redirect scheme")
			}
			// Never leak the GitHub PAT when redirected to an external CDN or object store.
			same := len(via) == 0 || sameOriginUrl(req.URL, via[0].URL)
			rawlog.Log("github redirect hops=%d host=%s cross_origin=%t auth_stripped=%t", len(via), req.URL.Host, !same, !same)
			if !same {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
	return &githubClient{apiBaseUrl: apiBaseUrl, http: client}
}

func (c *githubClient) checkAccess(ctx context.Context, token, owner, repo string) tokenAccess {
	if token == "" {
		return tokenAccess{Error: "token is not configured"}
	}
	var repoInfo githubRepoInfo
	status, err := c.doJson(ctx, token, "repo", http.MethodGet, c.repoUrl(owner, repo, ""), nil, &repoInfo)
	if err != nil {
		return tokenAccess{Error: sanitizeGithubError(status)}
	}
	canWrite := repoInfo.Permissions.Push || repoInfo.Permissions.Maintain || repoInfo.Permissions.Admin
	result := tokenAccess{
		Ok:       true,
		CanWrite: canWrite,
	}
	var user githubUserInfo
	if uStatus, uErr := c.doJson(ctx, token, "user", http.MethodGet, c.apiBaseUrl+"/user", nil, &user); uErr == nil && uStatus == http.StatusOK {
		result.Login = user.Login
	}
	if !canWrite {
		result.Error = "token does not grant Contents write permission on this repository"
	}
	return result
}

func (c *githubClient) listReleases(ctx context.Context, token, owner, repo string) ([]githubRelease, error) {
	var all []githubRelease
	truncated := true
	for page := 1; page <= githubMaxPages; page++ {
		endpoint := c.repoUrl(owner, repo, fmt.Sprintf("/releases?per_page=%d&page=%d", githubPerPage, page))
		var batch []githubRelease
		status, err := c.doJson(ctx, token, "list-releases", http.MethodGet, endpoint, nil, &batch)
		if err != nil {
			if status == http.StatusNotFound && page == 1 {
				return nil, fmt.Errorf("%w: repository not found", fault.StoreGithubRejected)
			}
			return nil, mapGithubStatus(status, err)
		}
		all = append(all, batch...)
		if len(batch) < githubPerPage {
			truncated = false
			break
		}
	}
	if truncated {
		return nil, fmt.Errorf("%w: repository has more than %d release pages", fault.StoreGithubRejected, githubMaxPages)
	}
	return all, nil
}

func (c *githubClient) downloadAsset(ctx context.Context, token string, asset githubAsset) ([]byte, error) {
	end := rawlog.Begin("github download-asset")
	defer end()

	target := asset.BrowserDownloadUrl
	accept := "application/octet-stream"
	if token != "" && asset.Url != "" {
		target = asset.Url
	}
	if target == "" {
		return nil, fmt.Errorf("%w: missing asset download URL", fault.StoreGithubUnavailable)
	}

	reqCtx, cancel := context.WithTimeout(rawlog.TraceHttp(ctx, "github"), githubRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		rawlog.Log("github op=download-asset host=%s status=0 bytes=0 error=%s", "", rawlog.Error(err))
		return nil, err
	}
	req.Header.Set("User-Agent", githubUserAgent)
	req.Header.Set("Accept", accept)
	if token != "" && asset.Url != "" && sameOrigin(target, c.apiBaseUrl) {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-GitHub-Api-Version", githubApiVersion)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		rawlog.Log("github op=download-asset host=%s status=0 bytes=0 error=%s", req.URL.Host, rawlog.Error(err))
		return nil, fmt.Errorf("%w: %v", fault.StoreGithubUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		outErr := mapGithubStatus(resp.StatusCode, fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, asset.Name))
		rawlog.Log("github op=download-asset host=%s status=%d bytes=0 error=%s", req.URL.Host, resp.StatusCode, fault.Of(outErr))
		return nil, outErr
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGithubDownloadBytes+1))
	if err != nil {
		rawlog.Log("github op=download-asset host=%s status=%d bytes=%d error=%s", req.URL.Host, resp.StatusCode, len(raw), rawlog.Error(err))
		return nil, fmt.Errorf("%w: %v", fault.StoreGithubUnavailable, err)
	}
	if len(raw) > maxGithubDownloadBytes {
		rawlog.Log("github op=download-asset host=%s status=%d bytes=%d error=%s", req.URL.Host, resp.StatusCode, len(raw), fault.Of(fault.FileTooLarge))
		return nil, fmt.Errorf("%w: asset %s exceeds download limit", fault.FileTooLarge, asset.Name)
	}
	rawlog.Log("github op=download-asset host=%s status=%d bytes=%d error=none", req.URL.Host, resp.StatusCode, len(raw))
	return raw, nil
}

func (c *githubClient) createDraftRelease(ctx context.Context, token, owner, repo, tagName, name, body string) (githubRelease, error) {
	payload := map[string]any{
		"tag_name": tagName,
		"name":     name,
		"body":     body,
		"draft":    true,
	}
	var out githubRelease
	status, err := c.doJson(ctx, token, "create-release", http.MethodPost, c.repoUrl(owner, repo, "/releases"), payload, &out)
	if err != nil {
		return githubRelease{}, mapGithubStatus(status, err)
	}
	return out, nil
}

func (c *githubClient) updateRelease(ctx context.Context, token, owner, repo string, releaseId int64, tagName, name, body string, draft *bool) (githubRelease, error) {
	payload := map[string]any{
		"tag_name": tagName,
		"name":     name,
		"body":     body,
	}
	if draft != nil {
		payload["draft"] = *draft
		if !*draft {
			payload["make_latest"] = "true"
		}
	}
	var out githubRelease
	status, err := c.doJson(ctx, token, "update-release", http.MethodPatch, c.repoUrl(owner, repo, "/releases/"+strconv.FormatInt(releaseId, 10)), payload, &out)
	if err != nil {
		return githubRelease{}, mapGithubStatus(status, err)
	}
	return out, nil
}

func (c *githubClient) repoIsEmpty(ctx context.Context, token, owner, repo string) (bool, error) {
	var branches []struct {
		Name string `json:"name"`
	}
	status, err := c.doJson(ctx, token, "list-branches", http.MethodGet, c.repoUrl(owner, repo, "/branches?per_page=1"), nil, &branches)
	if err != nil {
		return false, mapGithubStatus(status, err)
	}
	return len(branches) == 0, nil
}

func (c *githubClient) uploadAsset(ctx context.Context, token, uploadUrlTemplate, assetName, contentType string, body io.Reader, size int64) (githubAsset, error) {
	return c.uploadAssetWithProgress(ctx, token, uploadUrlTemplate, assetName, contentType, body, size, nil)
}

func (c *githubClient) uploadAssetWithProgress(ctx context.Context, token, uploadUrlTemplate, assetName, contentType string, body io.Reader, size int64, onProgress func(sent, total int64)) (githubAsset, error) {
	end := rawlog.Begin("github upload-asset")
	defer end()

	baseUrl := uploadUrlTemplate
	if cut, _, ok := strings.Cut(baseUrl, "{"); ok {
		baseUrl = cut
	}
	target := baseUrl + "?name=" + url.QueryEscape(assetName)

	var reader io.Reader = body
	if onProgress != nil {
		reader = &progressReader{r: body, total: size, onProgress: onProgress}
	}

	reqCtx, cancel := context.WithTimeout(rawlog.TraceHttp(ctx, "github"), githubUploadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, reader)
	if err != nil {
		rawlog.Log("github op=upload-asset host=%s status=0 bytes=%d error=%s", "", size, rawlog.Error(err))
		return githubAsset{}, err
	}
	req.ContentLength = size
	req.Header.Set("User-Agent", githubUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubApiVersion)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.http.Do(req)
	if err != nil {
		rawlog.Log("github op=upload-asset host=%s status=0 bytes=%d error=%s", req.URL.Host, size, rawlog.Error(err))
		return githubAsset{}, fmt.Errorf("%w: %v", fault.StoreGithubUnavailable, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGithubMetaBytes+1))
	if err != nil {
		rawlog.Log("github op=upload-asset host=%s status=%d bytes=%d error=%s", req.URL.Host, resp.StatusCode, size, rawlog.Error(err))
		return githubAsset{}, fmt.Errorf("%w: %v", fault.StoreGithubUnavailable, err)
	}
	if int64(len(raw)) > maxGithubMetaBytes {
		rawlog.Log("github op=upload-asset host=%s status=%d bytes=%d error=response_too_large", req.URL.Host, resp.StatusCode, size)
		return githubAsset{}, fmt.Errorf("%w: GitHub response exceeds limit", fault.StoreGithubUnavailable)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := parseGithubApiError(resp.StatusCode, raw)
		outErr := mapGithubStatus(resp.StatusCode, apiErr)
		rawlog.Log("github op=upload-asset host=%s status=%d bytes=%d error=%s detail=%q", req.URL.Host, resp.StatusCode, size, fault.Of(outErr), apiErr.Error())
		return githubAsset{}, outErr
	}
	var out githubAsset
	if err := json.Unmarshal(raw, &out); err != nil {
		rawlog.Log("github op=upload-asset host=%s status=%d bytes=%d error=%s", req.URL.Host, resp.StatusCode, size, rawlog.Error(err))
		return githubAsset{}, fmt.Errorf("%w: decode uploaded asset: %v", fault.StoreGithubUnavailable, err)
	}
	rawlog.Log("github op=upload-asset host=%s status=%d bytes=%d error=none", req.URL.Host, resp.StatusCode, size)
	return out, nil
}

func (c *githubClient) deleteAsset(ctx context.Context, token, owner, repo string, assetId int64) error {
	status, err := c.doJson(ctx, token, "delete-asset", http.MethodDelete, c.repoUrl(owner, repo, "/releases/assets/"+strconv.FormatInt(assetId, 10)), nil, nil)
	if err != nil && status != http.StatusNotFound {
		return mapGithubStatus(status, err)
	}
	return nil
}

func (c *githubClient) deleteRelease(ctx context.Context, token, owner, repo string, releaseId int64) error {
	status, err := c.doJson(ctx, token, "delete-release", http.MethodDelete, c.repoUrl(owner, repo, "/releases/"+strconv.FormatInt(releaseId, 10)), nil, nil)
	if err != nil && status != http.StatusNotFound {
		return mapGithubStatus(status, err)
	}
	return nil
}

func (c *githubClient) repoUrl(owner, repo, suffix string) string {
	return c.apiBaseUrl + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + suffix
}

func (c *githubClient) doJson(ctx context.Context, token, op, method, target string, inBody any, out any) (int, error) {
	end := rawlog.Begin("github " + op)
	defer end()

	var bodyReader io.Reader
	if inBody != nil {
		encoded, err := json.Marshal(inBody)
		if err != nil {
			return 0, err
		}
		bodyReader = bytes.NewReader(encoded)
	}

	reqCtx, cancel := context.WithTimeout(rawlog.TraceHttp(ctx, "github"), githubRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, target, bodyReader)
	if err != nil {
		rawlog.Log("github op=%s method=%s host=%s status=0 bytes=0 error=%s", op, method, "", rawlog.Error(err))
		return 0, err
	}
	req.Header.Set("User-Agent", githubUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubApiVersion)
	if inBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		rawlog.Log("github op=%s method=%s host=%s status=0 bytes=0 error=%s", op, method, req.URL.Host, rawlog.Error(err))
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGithubMetaBytes+1))
	if err != nil {
		rawlog.Log("github op=%s method=%s host=%s status=%d bytes=%d error=%s", op, method, req.URL.Host, resp.StatusCode, len(raw), rawlog.Error(err))
		return resp.StatusCode, err
	}
	if int64(len(raw)) > maxGithubMetaBytes {
		rawlog.Log("github op=%s method=%s host=%s status=%d bytes=%d error=response_too_large", op, method, req.URL.Host, resp.StatusCode, len(raw))
		return resp.StatusCode, fmt.Errorf("%w: GitHub response exceeds limit", fault.StoreGithubUnavailable)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		outErr := parseGithubApiError(resp.StatusCode, raw)
		rawlog.Log("github op=%s method=%s host=%s status=%d bytes=%d error=http_%d detail=%q", op, method, req.URL.Host, resp.StatusCode, len(raw), resp.StatusCode, outErr.Error())
		return resp.StatusCode, outErr
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			rawlog.Log("github op=%s method=%s host=%s status=%d bytes=%d error=%s", op, method, req.URL.Host, resp.StatusCode, len(raw), rawlog.Error(err))
			return resp.StatusCode, err
		}
	}
	rawlog.Log("github op=%s method=%s host=%s status=%d bytes=%d error=none", op, method, req.URL.Host, resp.StatusCode, len(raw))
	return resp.StatusCode, nil
}

type progressReader struct {
	r          io.Reader
	sent       int64
	total      int64
	lastPct    int
	lastEmit   time.Time
	onProgress func(sent, total int64)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.sent += int64(n)
		pct := 0
		if p.total > 0 {
			pct = min(99, int(p.sent*100/p.total))
		}
		now := time.Now()
		if p.lastEmit.IsZero() || pct > p.lastPct || now.Sub(p.lastEmit) >= uploadProgressInterval || p.sent >= p.total {
			p.lastPct = pct
			p.lastEmit = now
			p.onProgress(p.sent, p.total)
		}
	}
	return n, err
}

type githubApiError struct {
	Status  int
	Message string
	Details []string
}

func (e *githubApiError) Error() string {
	base := fmt.Sprintf("GitHub HTTP %d", e.Status)
	if e.Message != "" {
		base += ": " + e.Message
	}
	if len(e.Details) > 0 {
		base += " (" + strings.Join(e.Details, "; ") + ")"
	}
	return base
}

func parseGithubApiError(status int, raw []byte) error {
	var body struct {
		Message string `json:"message"`
		Errors  []struct {
			Resource string `json:"resource"`
			Field    string `json:"field"`
			Code     string `json:"code"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return &githubApiError{Status: status}
	}
	details := make([]string, 0, len(body.Errors))
	for _, item := range body.Errors {
		var parts []string
		if item.Resource != "" {
			parts = append(parts, item.Resource)
		}
		if item.Field != "" {
			parts = append(parts, item.Field)
		}
		if item.Code != "" {
			parts = append(parts, item.Code)
		}
		desc := strings.Join(parts, ".")
		if item.Message != "" {
			if desc != "" {
				desc += ": " + item.Message
			} else {
				desc = item.Message
			}
		}
		if desc != "" {
			details = append(details, desc)
		}
	}
	return &githubApiError{
		Status:  status,
		Message: body.Message,
		Details: details,
	}
}

func mapGithubStatus(status int, err error) error {
	if err == nil {
		err = fmt.Errorf("GitHub HTTP %d", status)
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: %w", fault.StoreTokenRejected, err)
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %w", fault.StoreGithubRejected, err)
	default:
		return fmt.Errorf("%w: %w", fault.StoreGithubUnavailable, err)
	}
}

func sanitizeGithubError(status int) string {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "GitHub rejected the token or permissions are insufficient"
	}
	if status == http.StatusNotFound {
		return "repository not found or inaccessible with this token"
	}
	return "GitHub API request failed"
}

func sameOrigin(rawA, rawB string) bool {
	a, errA := url.Parse(rawA)
	b, errB := url.Parse(rawB)
	if errA != nil || errB != nil {
		return false
	}
	return sameOriginUrl(a, b)
}

func sameOriginUrl(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
