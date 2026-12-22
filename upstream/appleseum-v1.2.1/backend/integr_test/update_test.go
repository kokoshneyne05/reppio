package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"appleseum/backend/internal/account"
	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/session"
	"appleseum/backend/internal/wire"
)

func TestUpdateEndpointAccessAndPayload(t *testing.T) {
	releaseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"appleseum-v1.3.0","published_at":"2026-12-10T10:00:00Z","draft":false,"prerelease":false}`))
	}))
	defer releaseSrv.Close()

	t.Run("local mode", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
			t.Fatal(err)
		}
		app, err := newTestServer(server.Config{
			DataDir:              dir,
			UpdateReleaseUrl:     releaseSrv.URL,
			UpdateCurrentVersion: "1.2.0",
			UpdateHttpClient:     releaseSrv.Client(),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer app.Close()

		ts := httptest.NewServer(app.Handler())
		defer ts.Close()
		client := ts.Client()

		var state wire.State
		apiJson(t, client, ts.URL, "", http.MethodGet, "/api/state", nil, http.StatusOK, &state)

		var status wire.UpdateStatus
		apiJson(t, client, ts.URL, state.Csrf, http.MethodGet, "/api/update", nil, http.StatusOK, &status)
		if !status.Available || status.CurrentVersion != "1.2.0" || status.LatestVersion != "1.3.0" || status.PublishedAt != "2026-12-10T10:00:00Z" {
			t.Fatalf("unexpected local update status: %+v", status)
		}
	})

	t.Run("public mode", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
			t.Fatal(err)
		}
		app, err := newTestServer(server.Config{
			DataDir:              dir,
			Public:               true,
			UpdateReleaseUrl:     releaseSrv.URL,
			UpdateCurrentVersion: "1.2.0",
			UpdateHttpClient:     releaseSrv.Client(),
			Apple: &testApple{
				signIn: func(_ context.Context, login, password, code string) (account.Session, error) {
					return &fakeApple{owner: strings.Split(login, "@")[0]}, nil
				},
				open: func(record db.Identity) (account.Session, error) {
					return &fakeApple{owner: record.Owner}, nil
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer app.Close()

		ts := httptest.NewTLSServer(app.Handler())
		defer ts.Close()

		anon := newBrowser(t, ts)
		anon.request(http.MethodGet, "/api/update", nil, http.StatusNotFound, nil)

		appleUser := newBrowser(t, ts)
		appleUser.login("alice@example.test", "pw")
		appleUser.request(http.MethodGet, "/api/update", nil, http.StatusNotFound, nil)

		admin := newBrowser(t, ts)
		admin.login(session.ServiceLogin, app.ServicePassword())
		var status wire.UpdateStatus
		admin.request(http.MethodGet, "/api/update", nil, http.StatusOK, &status)
		if !status.Available || status.LatestVersion != "1.3.0" {
			t.Fatalf("unexpected service admin update status: %+v", status)
		}
	})
}
