package updatecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckReleaseVersionsAndCaching(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2_026, 12, 10, 12, 0, 0, 0, time.UTC)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("ETag", `"v120"`)
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","published_at":"2026-12-10T10:00:00Z","draft":false,"prerelease":false}`))
	}))
	defer srv.Close()

	for _, current := range []string{"0.0.0", "1.1.0", "1.2.0-rc.1"} {
		hits.Store(0)
		svc := New(Config{
			ReleaseUrl:     srv.URL,
			CurrentVersion: current,
			HttpClient:     srv.Client(),
			Now:            func() time.Time { return now },
		})
		got := svc.Check(ctx)
		if !got.Available || got.LatestVersion != "1.2.0" || got.PublishedAt != "2026-12-10T10:00:00Z" {
			t.Fatalf("current=%q: Check() = %+v, want available=true latest=1.2.0", current, got)
		}
		got2 := svc.Check(ctx)
		if !got2.Available || got2.LatestVersion != "1.2.0" || hits.Load() != 1 {
			t.Fatalf("current=%q: expected 1h cache hit with 1 HTTP call, hits=%d got=%+v", current, hits.Load(), got2)
		}
	}

	for _, current := range []string{"1.2.0", "1.3.0"} {
		svc := New(Config{
			ReleaseUrl:     srv.URL,
			CurrentVersion: current,
			HttpClient:     srv.Client(),
			Now:            func() time.Time { return now },
		})
		got := svc.Check(ctx)
		if got.Available {
			t.Fatalf("current=%q: expected available=false, got %+v", current, got)
		}
	}
}

func TestCheckEtagNotModifiedRefreshesTtl(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2_026, 12, 10, 12, 0, 0, 0, time.UTC)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.Header().Set("ETag", `"rel-120"`)
			_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","published_at":"2026-12-10T10:00:00Z","draft":false,"prerelease":false}`))
			return
		}
		if r.Header.Get("If-None-Match") != `"rel-120"` {
			t.Errorf("expected If-None-Match=\"rel-120\", got %q", r.Header.Get("If-None-Match"))
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()

	svc := New(Config{
		ReleaseUrl:     srv.URL,
		CurrentVersion: "1.1.0",
		HttpClient:     srv.Client(),
		Now:            func() time.Time { return now },
	})
	first := svc.Check(ctx)
	if !first.Available || first.LatestVersion != "1.2.0" {
		t.Fatalf("first Check = %+v", first)
	}

	now = now.Add(successCacheTtl + time.Second)
	second := svc.Check(ctx)
	if !second.Available || second.LatestVersion != "1.2.0" || hits.Load() != 2 {
		t.Fatalf("after 304 Check = %+v hits=%d", second, hits.Load())
	}

	now = now.Add(5 * time.Minute)
	third := svc.Check(ctx)
	if !third.Available || hits.Load() != 2 {
		t.Fatalf("expected refreshed TTL after 304, hits=%d got=%+v", hits.Load(), third)
	}
}

func TestCheckIgnoresDraftPrereleaseAndBacksOffErrors(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2_026, 12, 10, 12, 0, 0, 0, time.UTC)

	for _, body := range []string{
		`{"tag_name":"v1.3.0","published_at":"2026-12-10T10:00:00Z","draft":true,"prerelease":false}`,
		`{"tag_name":"v1.3.0","published_at":"2026-12-10T10:00:00Z","draft":false,"prerelease":true}`,
		`not-json`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		svc := New(Config{
			ReleaseUrl:     srv.URL,
			CurrentVersion: "1.2.0",
			HttpClient:     srv.Client(),
			Now:            func() time.Time { return now },
		})
		if got := svc.Check(ctx); got.Available {
			srv.Close()
			t.Fatalf("body=%s: expected available=false, got %+v", body, got)
		}
		srv.Close()
	}

	var hits atomic.Int32
	fail := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.3.0","published_at":"2026-12-10T10:00:00Z","draft":false,"prerelease":false}`))
	}))
	defer srv.Close()

	svc := New(Config{
		ReleaseUrl:     srv.URL,
		CurrentVersion: "1.2.0",
		HttpClient:     srv.Client(),
		Now:            func() time.Time { return now },
	})
	if got := svc.Check(ctx); got.Available || hits.Load() != 1 {
		t.Fatalf("expected failure available=false, got %+v hits=%d", got, hits.Load())
	}

	fail = false
	now = now.Add(5 * time.Minute)
	if got := svc.Check(ctx); got.Available || hits.Load() != 1 {
		t.Fatalf("expected backoff cache within 10m, got %+v hits=%d", got, hits.Load())
	}

	now = now.Add(6 * time.Minute)
	if got := svc.Check(ctx); !got.Available || got.LatestVersion != "1.3.0" || hits.Load() != 2 {
		t.Fatalf("expected recovery after 10m backoff, got %+v hits=%d", got, hits.Load())
	}
}

func TestCheckDisabledMakesNoRequests(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	svc := New(Config{
		ReleaseUrl:     srv.URL,
		CurrentVersion: "1.2.0",
		HttpClient:     srv.Client(),
		Disabled:       true,
	})
	got := svc.Check(context.Background())
	if got.Available || got.CurrentVersion != "1.2.0" || hits.Load() != 0 {
		t.Fatalf("disabled Check = %+v hits=%d", got, hits.Load())
	}
}

func TestCheckParsesProductPrefixedReleaseTags(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		tag         string
		wantAvail   bool
		wantVersion string
	}{
		{tag: "appleseum-v1.1.0", wantAvail: true, wantVersion: "1.1.0"},
		{tag: "appleseum-v1.2.0", wantAvail: true, wantVersion: "1.2.0"},
		{tag: "APPLESEUM-v1.3.0", wantAvail: true, wantVersion: "1.3.0"},
		{tag: "other-v1.2.0", wantAvail: false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"tag_name":"` + tc.tag + `","published_at":"2026-12-05T20:36:24Z","draft":false,"prerelease":false}`))
		}))
		svc := New(Config{
			ReleaseUrl:     srv.URL,
			CurrentVersion: "0.0.0",
			HttpClient:     srv.Client(),
		})
		got := svc.Check(ctx)
		srv.Close()
		if got.Available != tc.wantAvail || got.LatestVersion != tc.wantVersion {
			t.Fatalf("tag=%q: got %+v, want available=%t latest=%q", tc.tag, got, tc.wantAvail, tc.wantVersion)
		}
	}
}
