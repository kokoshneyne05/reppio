package integration_test

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/wire"
)

func TestShareQrUrlAndRemovedServerEndpoint(t *testing.T) {
	t.Run("loopback without remote host omits qrUrl and /qr returns 404", func(t *testing.T) {
		h := launch(t, t.TempDir(), nil)
		defer h.close()
		id := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "file.ipa", importFixture(t, "test.qr.nohost", "QR App")), 201)
		var share wire.Share
		h.request(t, "POST", "/api/shares", wire.Selection{Ids: []string{id}}, 201, &share)
		if share.QrUrl != "" {
			t.Fatalf("qrUrl=%q, want empty on loopback without remote host", share.QrUrl)
		}
		resp, err := h.client.Get(h.http.URL + "/api/shares/" + share.Id + "/qr")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET /api/shares/{id}/qr status=%d, want 404", resp.StatusCode)
		}
	})

	t.Run("loopback with remote host populates qrUrl", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
			t.Fatal(err)
		}
		app, err := newTestServer(server.Config{
			DataDir:    dir,
			Hosts:      []string{"localhost", "127.0.0.1", "appleseum.local"},
			RemoteHost: "appleseum.local",
		})
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(app.Handler())
		defer func() {
			ts.Close()
			app.Close()
		}()
		jar, _ := cookiejar.New(nil)
		client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
		h := &harness{app: app, http: ts, client: client}
		var state wire.State
		h.request(t, "GET", "/api/state", nil, 200, &state)
		h.csrf = state.Csrf

		id := doImport(t, client, importRequest(t, ts.URL, h.csrf, "file.ipa", importFixture(t, "test.qr.remote", "QR Remote")), 201)
		var share wire.Share
		h.request(t, "POST", "/api/shares", wire.Selection{Ids: []string{id}}, 201, &share)
		for _, rawUrl := range []string{share.Url, share.QrUrl} {
			installLink, err := url.Parse(rawUrl)
			if err != nil {
				t.Fatal(err)
			}
			manifestLink, err := url.Parse(installLink.Query().Get("url"))
			if err != nil || manifestLink.Host != "appleseum.local:8443" {
				t.Fatalf("manifest URL in %q = %v (%v), want appleseum.local:8443", rawUrl, manifestLink, err)
			}
		}

		var fetched wire.Share
		h.request(t, "GET", "/api/shares/"+share.Id, nil, 200, &fetched)
		if fetched.QrUrl != share.QrUrl || fetched.QrUrl == "" {
			t.Fatalf("GET /api/shares/{id} qrUrl=%q, want %q", fetched.QrUrl, share.QrUrl)
		}
	})
}

func TestSharePublicQrUrlRespectsShareScope(t *testing.T) {
	_, ts, _ := publicAppWithSharedApps(t, true)
	one, two := newBrowser(t, ts), newBrowser(t, ts)
	one.login("one@example.test", "fixture")
	two.login("two@example.test", "fixture")
	item := one.download("1")
	var share wire.Share
	one.request("POST", "/api/shares", wire.Selection{Ids: []string{item.Id}}, 201, &share)
	if share.QrUrl == "" {
		t.Fatal("expected non-empty public share qrUrl")
	}
	two.request("GET", "/api/shares/"+share.Id, nil, 404, nil)
}
