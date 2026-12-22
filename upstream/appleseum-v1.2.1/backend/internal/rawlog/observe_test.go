package rawlog

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"
)

func TestDnsFailureKeepsTransportCauseWithoutUrl(t *testing.T) {
	err := &url.Error{
		Op:  "Get",
		URL: "https://private-credential@example.com/private-token",
		Err: &net.DNSError{
			Name:        "example.com",
			Server:      "192.0.2.53:53",
			IsTimeout:   true,
			IsTemporary: true,
			UnwrapErr:   &net.OpError{Op: "read", Net: "udp", Err: context.DeadlineExceeded},
		},
	}
	got := Error(err)
	for _, want := range []string{`name="example.com"`, `server="192.0.2.53:53"`, "timeout=true", "operation=read", "network=udp", "cause=deadline"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "private-") || strings.Contains(got, "https://") {
		t.Fatalf("URL leaked: %s", got)
	}
}

func TestDnsFallbackRecordsAttemptsAndVpnHintWithoutUrl(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.log")
	closeLog, err := Start(path)
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	observeDns(applekit.DnsEvent{Kind: "failure", Host: "example.com", Strategy: "system", Network: "system", Duration: time.Second,
		Err: &url.Error{URL: "https://private-credential@example.com/private-token", Err: context.DeadlineExceeded}})
	observeDns(applekit.DnsEvent{Kind: "fallback", Strategy: "system-tcp", Previous: "system", Provider: "system", Network: "tcp", VpnPossible: true})
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"apple DNS failure", "apple DNS fallback", `host="example.com"`, "duration=1s", "error=deadline", "VPN", "trying the system DNS over TCP"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q in %s", want, data)
		}
	}
	if strings.Contains(string(data), "private-") {
		t.Fatal("DNS diagnostic leaked a URL")
	}
}

func TestStoreAdminRouteAnonymization(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/api/store-admin/stores", "/api/store-admin/stores"},
		{"/api/store-admin/stores/secret-owner/secret-repo", "/api/store-admin/stores/<repo>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/token", "/api/store-admin/stores/<repo>/token"},
		{"/api/store-admin/stores/secret-owner/secret-repo/token/check", "/api/store-admin/stores/<repo>/token/check"},
		{"/api/store-admin/stores/secret-owner/secret-repo/sync", "/api/store-admin/stores/<repo>/sync"},
		{"/api/store-admin/stores/secret-owner/secret-repo/push", "/api/store-admin/stores/<repo>/push"},
		{"/api/store-admin/stores/secret-owner/secret-repo/icons/0123456789abcdef.png", "/api/store-admin/stores/<repo>/icons/<icon>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/check/upload", "/api/store-admin/stores/<repo>/check/upload"},
		{"/api/store-admin/stores/secret-owner/secret-repo/check/library/lib-secret-id", "/api/store-admin/stores/<repo>/check/library/<id>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/add/upload", "/api/store-admin/stores/<repo>/add/upload"},
		{"/api/store-admin/stores/secret-owner/secret-repo/add/library/lib-secret-id", "/api/store-admin/stores/<repo>/add/library/<id>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/versions/ru.secret.app/0123456789abcdef0123456789abcdef01234567", "/api/store-admin/stores/<repo>/versions/<version>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/tags", "/api/store-admin/stores/<repo>/tags"},
		{"/api/store-admin/stores/secret-owner/secret-repo/tags/secret-tag-id", "/api/store-admin/stores/<repo>/tags/<id>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/apps/ru.secret.app", "/api/store-admin/stores/<repo>/apps/<app>"},
		{"/api/store-admin/stores/secret-owner/secret-repo/publish", "/api/store-admin/stores/<repo>/publish"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", tc.path+"?token=ghp_secret", nil)
		got := route(req)
		if got != tc.want {
			t.Fatalf("route(%q) = %q, want %q", tc.path, got, tc.want)
		}
		for _, leaked := range []string{"secret", "ru.secret.app", "0123456789abcdef"} {
			if strings.Contains(got, leaked) {
				t.Fatalf("route(%q) leaked %q in %q", tc.path, leaked, got)
			}
		}
	}
}

func TestHandlerLogsRoutePatternAndStatusWithoutValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.log")
	closeLog, err := Start(path)
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/library/unbind/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil && !strings.Contains(err.Error(), "not supported") {
			t.Errorf("ResponseController unwrap failed: %v", err)
		}
		w.WriteHeader(http.StatusConflict)
	})
	mux.HandleFunc("DELETE /api/drm-keys/{dsid}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /packages/{share}/{file}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	handler := Handler(mux)
	for _, tc := range []struct {
		method string
		target string
	}{
		{http.MethodPost, "/api/library/unbind/01900000-0000-7000-8000-000000000099?token=secret"},
		{http.MethodDelete, "/api/drm-keys/987654321"},
		{http.MethodGet, "/packages/01900000-0000-7000-8000-000000000001/01900000-0000-7000-8000-000000000002.ipa?t=abcdef1"},
	} {
		req := httptest.NewRequest(tc.method, tc.target, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}

	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"HTTP POST /api/library/unbind/{id} status=409",
		"HTTP DELETE /api/drm-keys/{dsid} status=204",
		"HTTP GET /packages/{share}/{file} status=200",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	for _, leak := range []string{"01900000", "987654321", "secret", "abcdef1"} {
		if strings.Contains(text, leak) {
			t.Fatalf("raw HTTP log leaked %q: %s", leak, text)
		}
	}
}

func TestRouteStripsUrlPrefixWithoutLeakingPrefix(t *testing.T) {
	SetUrlPrefix("/QNCCxnoSGmzp")
	defer SetUrlPrefix("")

	if got := route(httptest.NewRequest(http.MethodGet, "/QNCCxnoSGmzp/api/health", nil)); got != "/api/health" {
		t.Fatalf("route with urlPrefix = %q, want /api/health", got)
	}
	if got := route(httptest.NewRequest(http.MethodPost, "/QNCCxnoSGmzp/api/custom/path", nil)); got != "/api/<other>" {
		t.Fatalf("other route with urlPrefix = %q, want /api/<other>", got)
	}
	if got := route(httptest.NewRequest(http.MethodGet, "/QNCCxnoSGmzp/", nil)); got != "<frontend-or-file>" {
		t.Fatalf("root route with urlPrefix = %q, want <frontend-or-file>", got)
	}
	if got := route(httptest.NewRequest(http.MethodGet, "/QNCCxnoSGmzp", nil)); got != "<frontend-or-file>" {
		t.Fatalf("exact urlPrefix route = %q, want <frontend-or-file>", got)
	}
}
