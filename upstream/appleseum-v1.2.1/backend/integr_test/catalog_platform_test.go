package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/account"
	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/wire"
)

type platformCachingApple struct {
	fakeApple
	mu        sync.Mutex
	seenKnown []map[int64]bool
}

func (p *platformCachingApple) CatalogWithOptions(ctx context.Context, options applekit.CatalogOptions, progress func(float64)) ([]applekit.CatalogApp, error) {
	progress(20)
	snapshot := make(map[int64]bool, len(options.KnownIos))
	for k, v := range options.KnownIos {
		snapshot[k] = v
	}
	p.mu.Lock()
	p.seenKnown = append(p.seenKnown, snapshot)
	p.mu.Unlock()

	if _, cached := options.KnownIos[6_504_287_215]; !cached && options.OnPlatformResolved != nil {
		options.OnPlatformResolved(6_504_287_215, true)
	}
	if _, cached := options.KnownIos[1_037_126_344]; !cached && options.OnPlatformResolved != nil {
		options.OnPlatformResolved(1_037_126_344, false)
	}
	progress(100)
	return []applekit.CatalogApp{
		{Id: 6_504_287_215, Name: "Happ - Proxy Utility", PurchasedAt: "2026-03-15", Delisted: true},
	}, nil
}

func TestCatalogRefreshPersistsAndClearsPlatformCache(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	client := &platformCachingApple{fakeApple: fakeApple{owner: "platform-cache"}}
	cfg := server.Config{
		DataDir: dir,
		Apple: &testApple{
			signIn: func(context.Context, string, string, string) (account.Session, error) { return client, nil },
			open:   func(db.Identity) (account.Session, error) { return client, nil },
		},
	}

	start := func() *harness {
		app, err := newTestServer(cfg)
		if err != nil {
			t.Fatal(err)
		}
		h := &harness{app: app, http: httptest.NewServer(app.Handler()), dist: httptest.NewServer(app.Distribution()), client: &http.Client{Timeout: 5 * time.Second}}
		var state wire.State
		h.request(t, "GET", "/api/state", nil, 200, &state)
		h.csrf = state.Csrf
		return h
	}

	h := start()
	defer func() {
		if h != nil {
			h.close()
		}
	}()
	h.request(t, "POST", "/api/login", wire.LoginRequest{Email: "synthetic@example.test", Password: "fixture"}, 200, nil)
	h.refresh(t)

	var page wire.CatalogPage
	h.request(t, "GET", "/api/catalog", nil, 200, &page)
	if page.Total != 1 || page.Items[0].Id != "6504287215" {
		t.Fatalf("unexpected catalog items: %+v", page)
	}

	// Reopen server to verify SQLite persistence of app_platforms across restarts.
	h.close()
	h = start()
	h.refresh(t)

	h.request(t, "DELETE", "/api/catalog", nil, 204, nil)
	h.refresh(t)

	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.seenKnown) != 3 {
		t.Fatalf("expected 3 catalog calls, got %d", len(client.seenKnown))
	}
	if len(client.seenKnown[0]) != 0 {
		t.Fatalf("first refresh should have empty KnownIos, got %+v", client.seenKnown[0])
	}
	second := client.seenKnown[1]
	if len(second) != 2 || !second[6_504_287_215] || second[1_037_126_344] {
		t.Fatalf("second refresh missing persisted KnownIos: %+v", second)
	}
	if len(client.seenKnown[2]) != 0 {
		t.Fatalf("refresh after ClearCatalog should have empty KnownIos, got %+v", client.seenKnown[2])
	}
}
