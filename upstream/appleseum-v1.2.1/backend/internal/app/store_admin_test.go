package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/storeadmin"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

func TestStoreAdminDisabledByDefaultAndPublicRejected(t *testing.T) {
	dir := dataDir(t)
	if err := (Config{DataDir: dir, Public: true, StoreAdmin: true}).Validate(); err == nil {
		t.Fatal("expected --store-admin + --public to fail validation")
	}

	a := newApp(t, dir, false)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/api/state", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/state = %d", rec.Code)
	}
	var state wire.State
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.Mode.StoreAdmin {
		t.Fatal("expected mode.storeAdmin=false without flag")
	}

	rec = httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost/api/store-admin/stores", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for /api/store-admin/stores when disabled, got %d", rec.Code)
	}
}

func TestStoreAdminHttpApiLifecycle(t *testing.T) {
	const pat = "github_pat_app_http_test"
	mockGh := newApiMockGithub(t, pat)
	dir := dataDir(t)

	a, err := New(Config{
		DataDir:             dir,
		StoreAdmin:          true,
		StoreAdminGithubUrl: mockGh.URL,
		StoreAdminInspect:   syntheticAppInspector(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	tokenCsrf := csrf(t, a)

	// State reports storeAdmin=true.
	stateRec := doAppReq(t, a, http.MethodGet, "/api/state", "", nil, "")
	if stateRec.Code != http.StatusOK {
		t.Fatalf("GET /api/state = %d", stateRec.Code)
	}
	var state wire.State
	_ = json.Unmarshal(stateRec.Body.Bytes(), &state)
	if !state.Mode.StoreAdmin {
		t.Fatal("expected mode.storeAdmin=true")
	}

	// CSRF is enforced on mutating store-admin routes.
	noCsrf := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores", "", strings.NewReader(`{"owner":"other","repo":"test-store"}`), "application/json")
	if noCsrf.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF, got %d", noCsrf.Code)
	}

	// List includes default repo; add and delete a custom repo.
	listRec := doAppReq(t, a, http.MethodGet, "/api/store-admin/stores", tokenCsrf, nil, "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /stores = %d", listRec.Code)
	}
	var list wire.StoreList
	_ = json.Unmarshal(listRec.Body.Bytes(), &list)
	if len(list.Stores) != 1 || list.Stores[0].Id != storeindex.DefStoreId {
		t.Fatalf("unexpected initial stores: %+v", list)
	}

	addRepo := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores", tokenCsrf, strings.NewReader(`{"owner":"other","repo":"test-store"}`), "application/json")
	if addRepo.Code != http.StatusCreated {
		t.Fatalf("POST /stores = %d (%s)", addRepo.Code, addRepo.Body.String())
	}
	delRepo := doAppReq(t, a, http.MethodDelete, "/api/store-admin/stores/other/test-store", tokenCsrf, nil, "")
	if delRepo.Code != http.StatusNoContent {
		t.Fatalf("DELETE /stores = %d", delRepo.Code)
	}

	// Save encrypted PAT and ensure Overview never leaks it.
	tokRec := doAppReq(t, a, http.MethodPut, "/api/store-admin/stores/hyperion-cs/appleseum-store/token", tokenCsrf, strings.NewReader(`{"token":"`+pat+`"}`), "application/json")
	if tokRec.Code != http.StatusOK {
		t.Fatalf("PUT /token = %d (%s)", tokRec.Code, tokRec.Body.String())
	}
	var chk wire.StoreTokenCheckResult
	_ = json.Unmarshal(tokRec.Body.Bytes(), &chk)
	if !chk.Ok || !chk.CanWrite {
		t.Fatalf("unexpected token check: %+v", chk)
	}

	syncRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/sync", tokenCsrf, nil, "")
	if syncRec.Code != http.StatusOK {
		t.Fatalf("POST /sync = %d (%s)", syncRec.Code, syncRec.Body.String())
	}
	if strings.Contains(syncRec.Body.String(), pat) {
		t.Fatal("PAT leaked in overview response")
	}

	// Client store list omits local/draft before any draft/local changes exist.
	initialSourcesRec := doAppReq(t, a, http.MethodGet, "/api/store/stores", tokenCsrf, nil, "")
	if initialSourcesRec.Code != http.StatusOK {
		t.Fatalf("GET /api/store/stores = %d", initialSourcesRec.Code)
	}
	var initialSources wire.StoreListResult
	_ = json.Unmarshal(initialSourcesRec.Body.Bytes(), &initialSources)
	if len(initialSources.Stores) != 1 || initialSources.Stores[0].Draft {
		t.Fatalf("expected no local/draft before changes, got %+v", initialSources)
	}

	// Create category, badge tag, attach tagIds on upload, edit bundle & create product, preview draft via /api/store/catalog?store=local/draft, and publish release.
	catRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/categories", tokenCsrf, strings.NewReader(`{"id":"utils","name":{"en":"Utilities","ru":"Утилиты"},"aliases":["Tools"]}`), "application/json")
	if catRec.Code != http.StatusOK {
		t.Fatalf("POST /categories = %d (%s)", catRec.Code, catRec.Body.String())
	}

	saveTagRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/tags", tokenCsrf, strings.NewReader(`{"name":{"en":"WebTag"},"color":"purple","weight":25,"aliases":["Веб"],"products":[],"bundles":[]}`), "application/json")
	if saveTagRec.Code != http.StatusOK {
		t.Fatalf("POST /tags = %d (%s)", saveTagRec.Code, saveTagRec.Body.String())
	}
	var ov wire.StoreOverview
	_ = json.Unmarshal(saveTagRec.Body.Bytes(), &ov)
	if ov.Index == nil || len(ov.Index.Tags) != 1 || ov.Index.Tags[0].Color != storeindex.TagColorPurple || ov.Index.Tags[0].Weight != 25 || len(ov.Index.Categories) != 1 {
		t.Fatalf("unexpected overview after POST /tags: %+v", ov)
	}
	webTagId := ov.Index.Tags[0].Id

	// Upload IPA for check & add with tagIds, fetch cached icon, edit bundle metadata, and publish release.
	ipaBytes := buildUploadTestIpa(t)
	checkRec := httptest.NewRequest(http.MethodPost, "http://localhost/api/store-admin/stores/hyperion-cs/appleseum-store/check/upload", bytes.NewReader(ipaBytes))
	checkRec.Header.Set("X-CSRF-Token", tokenCsrf)
	checkRec.Header.Set("Content-Disposition", `attachment; filename="app.ipa"`)
	checkRec.ContentLength = int64(len(ipaBytes))
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, checkRec)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /check/upload = %d (%s)", w.Code, w.Body.String())
	}
	var checkOut wire.StoreCheckResult
	_ = json.Unmarshal(w.Body.Bytes(), &checkOut)
	if !checkOut.Valid || checkOut.BundleId != "com.example.web" {
		t.Fatalf("unexpected check/upload result: %+v", checkOut)
	}

	addReq := httptest.NewRequest(http.MethodPost, "http://localhost/api/store-admin/stores/hyperion-cs/appleseum-store/add/upload?categoryIds=utils&country=ru&tagIds="+webTagId, bytes.NewReader(ipaBytes))
	addReq.Header.Set("X-CSRF-Token", tokenCsrf)
	addReq.Header.Set("Content-Disposition", `attachment; filename="app.ipa"`)
	addReq.ContentLength = int64(len(ipaBytes))
	w = httptest.NewRecorder()
	a.Handler().ServeHTTP(w, addReq)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /add/upload = %d (%s)", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &ov)
	if ov.HasDraft || !ov.HasLocalChanges || ov.PendingUploads != 1 || ov.Index == nil || len(ov.Index.Bundles) != 1 || len(ov.Index.Tags) != 1 || len(ov.Index.Bundles[0].Tags) != 1 || ov.Index.Bundles[0].Country != "ru" {
		t.Fatalf("unexpected overview after local add/upload: %+v", ov)
	}

	// Update manual bundle name and private aliases via HTTP PUT /bundles/{bundleId}.
	updRec := doAppReq(t, a, http.MethodPut, "/api/store-admin/stores/hyperion-cs/appleseum-store/bundles/com.example.web", tokenCsrf, strings.NewReader(`{"productId":"","name":"Web App Custom","country":"kz","categories":["utils"],"tags":["`+webTagId+`"],"aliases":["Custom Alias"]}`), "application/json")
	if updRec.Code != http.StatusOK {
		t.Fatalf("PUT /bundles/com.example.web = %d (%s)", updRec.Code, updRec.Body.String())
	}
	_ = json.Unmarshal(updRec.Body.Bytes(), &ov)
	if ov.Index.Bundles[0].Name != "Web App Custom" || ov.Index.Bundles[0].Country != "kz" || len(ov.Index.Bundles[0].Aliases) != 1 || ov.Index.Bundles[0].Aliases[0] != "Custom Alias" {
		t.Fatalf("unexpected bundle after PUT /bundles: %+v", ov.Index.Bundles[0])
	}

	iconName := ov.Index.Bundles[0].Icon
	// Upload a custom PNG icon and attach via a new product.
	var iconBuf bytes.Buffer
	customImg := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	_ = png.Encode(&iconBuf, customImg)
	upIconRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/icons", tokenCsrf, &iconBuf, "image/png")
	if upIconRec.Code != http.StatusOK {
		t.Fatalf("POST /icons = %d (%s)", upIconRec.Code, upIconRec.Body.String())
	}
	var upIcon wire.StoreIconUploadResult
	_ = json.Unmarshal(upIconRec.Body.Bytes(), &upIcon)
	prodRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/products", tokenCsrf, strings.NewReader(`{"name":"Web Product","aliases":["WP"],"icon":"`+upIcon.Icon+`","country":"ru","categories":["utils"],"tags":["`+webTagId+`"],"bundles":["com.example.web"]}`), "application/json")
	if prodRec.Code != http.StatusOK {
		t.Fatalf("POST /products = %d (%s)", prodRec.Code, prodRec.Body.String())
	}
	_ = json.Unmarshal(prodRec.Body.Bytes(), &ov)
	if len(ov.Index.Products) != 1 || ov.Index.Bundles[0].ProductId != ov.Index.Products[0].Id {
		t.Fatalf("unexpected product linkage: %+v", ov.Index)
	}

	// Storefront client preview shows local/draft source with edited product!
	sourcesRec := doAppReq(t, a, http.MethodGet, "/api/store/stores", tokenCsrf, nil, "")
	if sourcesRec.Code != http.StatusOK {
		t.Fatalf("GET /api/store/stores = %d", sourcesRec.Code)
	}
	var sources wire.StoreListResult
	_ = json.Unmarshal(sourcesRec.Body.Bytes(), &sources)
	if len(sources.Stores) != 2 || !sources.Stores[1].Draft || sources.Stores[1].Id != "local/draft" {
		t.Fatalf("expected local/draft preview source, got %+v", sources)
	}
	draftCatRec := doAppReq(t, a, http.MethodGet, "/api/store/catalog?store=local/draft", tokenCsrf, nil, "")
	if draftCatRec.Code != http.StatusOK {
		t.Fatalf("GET /api/store/catalog?store=local/draft = %d (%s)", draftCatRec.Code, draftCatRec.Body.String())
	}
	var draftCat wire.StoreCatalogPage
	_ = json.Unmarshal(draftCatRec.Body.Bytes(), &draftCat)
	if draftCat.Total != 1 || draftCat.Items[0].Name != "Web Product" {
		t.Fatalf("expected Web Product in draft preview catalog, got %+v", draftCat)
	}

	iconRec := doAppReq(t, a, http.MethodGet, "/api/store-admin/stores/hyperion-cs/appleseum-store/icons/"+iconName, tokenCsrf, nil, "")
	if iconRec.Code != http.StatusOK || iconRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("GET /icons/%s = %d ct=%q", iconName, iconRec.Code, iconRec.Header().Get("Content-Type"))
	}

	// Publish must fail with Conflict while local changes are unpushed.
	blockedPub := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/publish", tokenCsrf, nil, "")
	if blockedPub.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict before push, got %d (%s)", blockedPub.Code, blockedPub.Body.String())
	}

	pushRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/push", tokenCsrf, nil, "")
	if pushRec.Code != http.StatusOK {
		t.Fatalf("POST /push = %d (%s)", pushRec.Code, pushRec.Body.String())
	}
	_ = json.Unmarshal(pushRec.Body.Bytes(), &ov)
	if !ov.HasDraft || ov.HasLocalChanges || ov.PendingUploads != 0 {
		t.Fatalf("unexpected overview after push: %+v", ov)
	}
	pushedSourcesRec := doAppReq(t, a, http.MethodGet, "/api/store/stores", tokenCsrf, nil, "")
	if pushedSourcesRec.Code != http.StatusOK {
		t.Fatalf("GET /api/store/stores after push = %d", pushedSourcesRec.Code)
	}
	var pushedSources wire.StoreListResult
	_ = json.Unmarshal(pushedSourcesRec.Body.Bytes(), &pushedSources)
	if len(pushedSources.Stores) != 2 || !pushedSources.Stores[1].Draft || pushedSources.Stores[1].Id != "local/draft" {
		t.Fatalf("expected local/draft while pushed draft exists, got %+v", pushedSources)
	}

	pubRec := doAppReq(t, a, http.MethodPost, "/api/store-admin/stores/hyperion-cs/appleseum-store/publish", tokenCsrf, nil, "")
	if pubRec.Code != http.StatusOK {
		t.Fatalf("POST /publish = %d (%s)", pubRec.Code, pubRec.Body.String())
	}
	var pub wire.StorePublishResult
	_ = json.Unmarshal(pubRec.Body.Bytes(), &pub)
	if pub.ReleaseId == "" {
		t.Fatalf("expected published releaseId, got %+v", pub)
	}

	pubSourcesRec := doAppReq(t, a, http.MethodGet, "/api/store/stores", tokenCsrf, nil, "")
	if pubSourcesRec.Code != http.StatusOK {
		t.Fatalf("GET /api/store/stores after publish = %d", pubSourcesRec.Code)
	}
	var pubSources wire.StoreListResult
	_ = json.Unmarshal(pubSourcesRec.Body.Bytes(), &pubSources)
	if len(pubSources.Stores) != 1 || pubSources.Stores[0].Draft {
		t.Fatalf("expected local/draft to disappear after publish, got %+v", pubSources)
	}
}

func doAppReq(t *testing.T, a *App, method, path, csrfTok string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "http://localhost"+path, body)
	if csrfTok != "" {
		req.Header.Set("X-CSRF-Token", csrfTok)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	return rec
}

func buildUploadTestIpa(t *testing.T) []byte {
	t.Helper()
	manifestRaw, err := ipa.EncodePortableManifest([]ipa.PortableSinfRecipe{{
		SinfPath:  "Payload/Web.app/SC_Info/Web.sinf",
		InnerKey:  bytes.Repeat([]byte{0x11}, 16),
		InnerIviv: bytes.Repeat([]byte{0x22}, 16),
		Righ:      make([]byte, 80),
	}})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetNRGBA(x, y, color.NRGBA{R: 0x30, G: 0x60, B: 0xc0, A: 0xff})
		}
	}
	var iconBuf bytes.Buffer
	_ = png.Encode(&iconBuf, img)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for _, entry := range []struct {
		name string
		body []byte
	}{
		{"Payload/Web.app/Info.plist", []byte(strings.Repeat("a", 0) + `<plist><dict><key>bundleId</key><string>com.example.web</string><key>version</key><string>1.0</string><key>build</key><string>10</string><key>name</key><string>Web App</string><key>cdHash</key><string>` + strings.Repeat("c1", 20) + `</string></dict></plist>`)},
		{"Payload/Web.app/AppIcon.png", iconBuf.Bytes()},
		{ipa.PortableManifestFilename, manifestRaw},
	} {
		w, _ := zw.Create(entry.name)
		_, _ = w.Write(entry.body)
	}
	_ = zw.Close()
	return zipBuf.Bytes()
}

func syntheticAppInspector() storeadmin.InspectIpaFunc {
	return func(ipaPath string) (storeadmin.InspectResult, error) {
		zr, err := zip.OpenReader(ipaPath)
		if err != nil {
			return storeadmin.InspectResult{}, err
		}
		defer zr.Close()
		var iconRaw []byte
		for _, f := range zr.File {
			if strings.HasSuffix(f.Name, ".png") {
				rc, _ := f.Open()
				iconRaw, _ = io.ReadAll(rc)
				rc.Close()
			}
		}
		return storeadmin.InspectResult{
			Details: ipa.Details{
				Metadata: ipa.Metadata{
					Bundle:         "com.example.web",
					DisplayVersion: "1.0",
					Version:        "10",
					Name:           "Web App",
					MinimumOs:      "15.0",
				},
				CodeSign: ipa.CodeSignDetails{
					Status:    ipa.CodeSignAppleAppStore,
					Integrity: ipa.CodeSignIntegrityValid,
					CdHash:    strings.Repeat("c1", 20),
					CryptId:   1,
				},
				Privacy:                ipa.FilePrivacyClean,
				PortableManifest:       ipa.PortableValid,
				PortableManifestAtTail: true,
				PortableRecipeCount:    1,
			},
			Verify:  ipa.FairPlayVerifyVerified,
			IconRaw: iconRaw,
		}, nil
	}
}

func newApiMockGithub(t *testing.T, expectedTok string) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	var nextRel int64 = 10
	var nextAsset int64 = 1_000
	var releases []map[string]any
	assets := make(map[int64][]byte)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" && auth != "Bearer "+expectedTok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"test-admin"}`))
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
				"html_url":   fmt.Sprintf("%s/tag/%v", srv.URL, req["tag_name"]),
				"upload_url": fmt.Sprintf("%s/upload/%d{?name,label}", srv.URL, nextRel),
				"assets":     []map[string]any{},
			}
			releases = append([]map[string]any{rel}, releases...)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(rel)
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/"):
			idStr := strings.TrimPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/")
			id, _ := strconv.ParseInt(idStr, 10, 64)
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			for _, rel := range releases {
				if rel["id"].(int64) == id {
					rel["tag_name"] = req["tag_name"]
					rel["name"] = req["name"]
					rel["body"] = req["body"]
					if d, ok := req["draft"]; ok {
						rel["draft"] = d
					}
					rel["html_url"] = fmt.Sprintf("%s/tag/%v", srv.URL, req["tag_name"])
					_ = json.NewEncoder(w).Encode(rel)
					mu.Unlock()
					return
				}
			}
			mu.Unlock()
			http.NotFound(w, r)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/upload/"):
			relId, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/upload/"), 10, 64)
			body, _ := io.ReadAll(r.Body)
			name := r.URL.Query().Get("name")
			mu.Lock()
			nextAsset++
			aid := nextAsset
			assets[aid] = body
			assetObj := map[string]any{
				"id":                   aid,
				"name":                 name,
				"size":                 len(body),
				"url":                  fmt.Sprintf("%s/assets/%d", srv.URL, aid),
				"browser_download_url": fmt.Sprintf("%s/assets/%d", srv.URL, aid),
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
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/assets/"):
			aid, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/assets/"), 10, 64)
			mu.Lock()
			b := assets[aid]
			mu.Unlock()
			_, _ = w.Write(b)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/assets/"):
			aid, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/repos/hyperion-cs/appleseum-store/releases/assets/"), 10, 64)
			mu.Lock()
			for _, rel := range releases {
				cur := rel["assets"].([]map[string]any)
				var kept []map[string]any
				for _, a := range cur {
					if a["id"].(int64) != aid {
						kept = append(kept, a)
					}
				}
				rel["assets"] = kept
			}
			delete(assets, aid)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}
