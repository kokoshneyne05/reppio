package api

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/debuglog"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/session"
	"appleseum/backend/internal/storeadmin"
	"appleseum/backend/internal/wire"
)

func TestStoreAdminPushStreamReconnect(t *testing.T) {
	const pat = "github_pat_api_stream_test"

	var (
		mu          sync.Mutex
		nextRel     int64 = 10
		nextAsset   int64 = 1_000
		releases    []map[string]any
		assets      = make(map[int64][]byte)
		ipaStarted  = make(chan struct{})
		releaseIpa  = make(chan struct{})
		ipaOnce     sync.Once
	)
	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"api-maintainer"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/hyperion-cs/appleseum-store":
			_, _ = w.Write([]byte(`{"full_name":"hyperion-cs/appleseum-store","permissions":{"push":true,"pull":true}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/hyperion-cs/appleseum-store/releases":
			mu.Lock()
			_ = json.NewEncoder(w).Encode(releases)
			mu.Unlock()
		case r.Method == http.MethodPost && r.URL.Path == "/repos/hyperion-cs/appleseum-store/releases":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			nextRel++
			rel := map[string]any{
				"id":         nextRel,
				"tag_name":   req["tag_name"],
				"name":       req["name"],
				"body":       req["body"],
				"draft":      req["draft"],
				"html_url":   fmt.Sprintf("%s/tag/%v", ghSrv.URL, req["tag_name"]),
				"upload_url": fmt.Sprintf("%s/upload/%d{?name,label}", ghSrv.URL, nextRel),
				"assets":     []map[string]any{},
			}
			releases = append([]map[string]any{rel}, releases...)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(rel)
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/"):
			id, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/"), 10, 64)
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			for _, rel := range releases {
				if rel["id"].(int64) == id {
					rel["tag_name"] = req["tag_name"]
					rel["name"] = req["name"]
					rel["body"] = req["body"]
					rel["html_url"] = fmt.Sprintf("%s/tag/%v", ghSrv.URL, req["tag_name"])
					_ = json.NewEncoder(w).Encode(rel)
					mu.Unlock()
					return
				}
			}
			mu.Unlock()
			http.NotFound(w, r)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/upload/"):
			relId, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/upload/"), 10, 64)
			name := r.URL.Query().Get("name")
			body, _ := io.ReadAll(r.Body)
			if strings.HasSuffix(name, ".ipa") {
				ipaOnce.Do(func() { close(ipaStarted) })
				select {
				case <-releaseIpa:
				case <-r.Context().Done():
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
			}
			mu.Lock()
			nextAsset++
			aid := nextAsset
			assets[aid] = body
			assetObj := map[string]any{
				"id":                   aid,
				"name":                 name,
				"size":                 len(body),
				"url":                  fmt.Sprintf("%s/assets/%d", ghSrv.URL, aid),
				"browser_download_url": fmt.Sprintf("%s/assets/%d", ghSrv.URL, aid),
			}
			for _, rel := range releases {
				if rel["id"].(int64) == relId {
					rel["assets"] = append(rel["assets"].([]map[string]any), assetObj)
					break
				}
			}
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(assetObj)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/assets/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	dbg, err := debuglog.New(debuglog.Config{Directory: filepath.Join(dir, "logs")})
	if err != nil {
		t.Fatal(err)
	}
	defer dbg.Close()

	lib := library.New(d, nil, dbg.SystemError, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reg, err := session.New(ctx, session.Config{StoreAdmin: true, Report: dbg.SystemError}, d, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	sa, err := storeadmin.New(storeadmin.Config{
		DataDir:    dir,
		LocalKey:   reg.LocalKey(),
		ApiBaseUrl: ghSrv.URL,
		InspectFn: func(string) (storeadmin.InspectResult, error) {
			img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			for y := range 16 {
				for x := range 16 {
					img.SetNRGBA(x, y, color.NRGBA{R: 0x30, G: 0x60, B: 0xc0, A: 0xff})
				}
			}
			var iconBuf bytes.Buffer
			_ = png.Encode(&iconBuf, img)
			return storeadmin.InspectResult{
				Details: ipa.Details{
					Metadata: ipa.Metadata{
						Bundle:         "com.example.stream",
						DisplayVersion: "1.0",
						Version:        "10",
						Name:           "Stream App",
						MinimumOs:      "15.0",
					},
					CodeSign: ipa.CodeSignDetails{
						Status:    ipa.CodeSignAppleAppStore,
						Integrity: ipa.CodeSignIntegrityValid,
						CdHash:    strings.Repeat("d4", 20),
						CryptId:   1,
					},
					Privacy:                ipa.FilePrivacyClean,
					PortableManifest:       ipa.PortableValid,
					PortableManifestAtTail: true,
					PortableRecipeCount:    1,
				},
				Verify:  ipa.FairPlayVerifyVerified,
				IconRaw: iconBuf.Bytes(),
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sa.Close()

	if _, err := sa.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaPath := filepath.Join(t.TempDir(), "stream.ipa")
	manifestRaw, err := ipa.EncodePortableManifest([]ipa.PortableSinfRecipe{{
		SinfPath:  "Payload/Stream.app/SC_Info/Stream.sinf",
		InnerKey:  bytes.Repeat([]byte{0x11}, 16),
		InnerIviv: bytes.Repeat([]byte{0x22}, 16),
		Righ:      make([]byte, 80),
	}})
	if err != nil {
		t.Fatal(err)
	}
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for _, entry := range []struct {
		name string
		body []byte
	}{
		{"Payload/Stream.app/Info.plist", []byte("stub")},
		{ipa.PortableManifestFilename, manifestRaw},
	} {
		w, _ := zw.Create(entry.name)
		_, _ = w.Write(entry.body)
	}
	_ = zw.Close()
	if err := os.WriteFile(ipaPath, zipBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sa.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}

	srv := New(Config{
		StoreAdmin:        true,
		StoreAdminService: sa,
		Report:            dbg.SystemError,
	}, reg, d, lib, dbg, new(Limiter))
	httpSrv := httptest.NewServer(srv.Handler())
	defer httpSrv.Close()
	defer srv.Wait()
	defer srv.BeginShutdown()

	stateResp, err := http.Get(httpSrv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	var state wire.State
	if err := json.NewDecoder(stateResp.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	stateResp.Body.Close()

	// Start POST /push with a cancelable client request and abort it mid-upload.
	pushCtx, cancelPush := context.WithCancel(context.Background())
	pushReq, err := http.NewRequestWithContext(pushCtx, http.MethodPost, httpSrv.URL+"/api/store-admin/stores/hyperion-cs/appleseum-store/push", nil)
	if err != nil {
		t.Fatal(err)
	}
	pushReq.Header.Set("Accept", eventStream)
	pushReq.Header.Set("X-CSRF-Token", state.Csrf)

	postDone := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(pushReq)
		if err != nil {
			postDone <- err
			return
		}
		_, readErr := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		postDone <- readErr
	}()

	<-ipaStarted
	cancelPush()
	<-postDone

	// GET overview reports active push.
	ovResp, err := http.Get(httpSrv.URL + "/api/store-admin/stores/hyperion-cs/appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	var ov wire.StoreOverview
	if err := json.NewDecoder(ovResp.Body).Decode(&ov); err != nil {
		t.Fatal(err)
	}
	ovResp.Body.Close()
	if ov.Push == nil || ov.Push.Stage != wire.StoreAddUploading {
		t.Fatalf("expected active push in GET overview, got %+v", ov.Push)
	}

	// Re-attach via GET .../push NDJSON stream, release the upload, and verify final done event.
	watchReq, err := http.NewRequest(http.MethodGet, httpSrv.URL+"/api/store-admin/stores/hyperion-cs/appleseum-store/push", nil)
	if err != nil {
		t.Fatal(err)
	}
	watchReq.Header.Set("Accept", eventStream)
	watchResp, err := http.DefaultClient.Do(watchReq)
	if err != nil {
		t.Fatal(err)
	}
	defer watchResp.Body.Close()
	if ct := watchResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, eventStream) {
		t.Fatalf("unexpected GET /push Content-Type=%q", ct)
	}

	scanner := bufio.NewScanner(watchResp.Body)
	if !scanner.Scan() {
		t.Fatalf("expected initial NDJSON event, err=%v", scanner.Err())
	}
	var firstEv wire.StoreAddEvent
	if err := json.Unmarshal(scanner.Bytes(), &firstEv); err != nil {
		t.Fatal(err)
	}
	if firstEv.Stage != wire.StoreAddUploading {
		t.Fatalf("expected initial watched event stage=uploading, got %+v", firstEv)
	}

	close(releaseIpa)

	var lastEv wire.StoreAddEvent
	for scanner.Scan() {
		if err := json.Unmarshal(scanner.Bytes(), &lastEv); err != nil {
			t.Fatal(err)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if lastEv.Stage != wire.StoreAddDone || lastEv.Overview == nil || lastEv.Overview.Push != nil || lastEv.Overview.HasLocalChanges {
		t.Fatalf("unexpected final watched event: %+v", lastEv)
	}
}

func TestStoreAdminDetailErrorsOverHttp(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	dbg, err := debuglog.New(debuglog.Config{Directory: filepath.Join(dir, "logs")})
	if err != nil {
		t.Fatal(err)
	}
	defer dbg.Close()

	lib := library.New(d, nil, dbg.SystemError, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reg, err := session.New(ctx, session.Config{StoreAdmin: true, Report: dbg.SystemError}, d, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	sa, err := storeadmin.New(storeadmin.Config{
		DataDir:  dir,
		LocalKey: bytes.Repeat([]byte{0x33}, 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sa.Close()

	srv := New(Config{
		StoreAdmin:        true,
		StoreAdminService: sa,
		Report:            dbg.SystemError,
	}, reg, d, lib, dbg, new(Limiter))
	httpSrv := httptest.NewServer(srv.Handler())
	defer httpSrv.Close()
	defer srv.Wait()
	defer srv.BeginShutdown()

	stateResp, err := http.Get(httpSrv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	var state wire.State
	if err := json.NewDecoder(stateResp.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	stateResp.Body.Close()

	postJson := func(method, path string, payload any) (int, wire.Error) {
		var body io.Reader
		if payload != nil {
			raw, _ := json.Marshal(payload)
			body = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, httpSrv.URL+path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-CSRF-Token", state.Csrf)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var apiErr wire.Error
		_ = json.NewDecoder(resp.Body).Decode(&apiErr)
		return resp.StatusCode, apiErr
	}

	status, apiErr := postJson(http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/products", wire.StoreProductSaveRequest{})
	if status != http.StatusBadRequest || apiErr.Code != "store_invalid_product" || len(apiErr.Fields) != 4 {
		t.Fatalf("unexpected missing product fields response: status=%d err=%+v", status, apiErr)
	}

	if _, err := sa.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "finance",
		Name: map[string]string{"ru": "Финансы"},
	}); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.Set(x, y, color.NRGBA{R: 10, G: 100, B: 200, A: 255})
		}
	}
	_ = png.Encode(&pngBuf, img)
	iconRes, err := sa.UploadIcon("hyperion-cs", "appleseum-store", pngBuf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	ov, err := sa.SaveProduct(ctx, "hyperion-cs", "appleseum-store", wire.StoreProductSaveRequest{
		Name:       "Bank",
		Icon:       iconRes.Icon,
		Country:    "ru",
		Categories: []string{"finance"},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, apiErr = postJson(http.MethodDelete, "/api/store-admin/stores/hyperion-cs/appleseum-store/categories/finance", nil)
	if status != http.StatusConflict || apiErr.Code != "store_category_required_by_products" || len(apiErr.Items) != 1 || apiErr.Items[0] != ov.Index.Products[0].Id {
		t.Fatalf("unexpected blocked delete category response: status=%d err=%+v", status, apiErr)
	}
}
