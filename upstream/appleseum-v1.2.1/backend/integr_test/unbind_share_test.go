package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit"
	"github.com/hyperion-cs/appleseum/applekit/ipa"
	"howett.net/plist"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/wire"
)

type multiAccountDrmBackend struct {
	*drmAppleBackend
}

func (b *multiAccountDrmBackend) FetchFairPlayKeys(_ context.Context, _ *applekit.Authenticator, s account.Session) (applekit.FairPlayAccountKeys, error) {
	b.fetches.Add(1)
	if b.limitErr.Load() {
		return applekit.FairPlayAccountKeys{}, applekit.ErrMachineAuthorizationLimit
	}
	dsid, err := strconvParseTestOwner(s.OwnerId())
	if err != nil {
		dsid = 800_001
	}
	var key5 [16]byte
	for i := range key5 {
		key5[i] = byte(dsid&0xff) + byte(i)
	}
	return applekit.FairPlayAccountKeys{
		Dsid: dsid,
		User: uint32(dsid),
		Keys: []applekit.FairPlayKey{{KeyId: 5, ModelKey: key5}},
	}, nil
}

func modelKeyForTestAccount(dsid uint64) [16]byte {
	var k [16]byte
	for i := range k {
		k[i] = byte(dsid&0xff) + byte(i)
	}
	return k
}

func TestOneTimeDrmLoginIsolatesMainSessionAndHandlesTwoFactorAndSlots(t *testing.T) {
	backend := &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()}
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "800001")
	waitDrmStatus(t, h, wire.DrmReady)

	// One-time login requires 2FA first and must leave primary account 800001 untouched.
	var twoFaErr struct{ Code string }
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{
		Email:    "800002@example.test",
		Password: "secret-password",
	}, 401, &twoFaErr)
	if twoFaErr.Code != "two_factor_required" {
		t.Fatalf("expected two_factor_required, got %+v", twoFaErr)
	}

	var acquired wire.DrmKeySummary
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{
		Email:    "800002@example.test",
		Password: "secret-password",
		Code:     "123456",
	}, 200, &acquired)
	if acquired.Dsid != "800002" || acquired.Source != wire.DrmSourceOneTime || acquired.Current || acquired.UserHex != "000c3502" {
		t.Fatalf("unexpected one-time acquired key summary: %+v", acquired)
	}

	var state wire.State
	h.request(t, "GET", "/api/state", nil, 200, &state)
	if state.Account == nil || state.Account.Id != "800001" {
		t.Fatalf("one-time DRM login mutated main account: %+v", state.Account)
	}

	// Slot limit rejection on one-time login returns 409 drm_slot_limit.
	backend.limitErr.Store(true)
	var limitErr struct{ Code string }
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{
		Email:    "800003@example.test",
		Password: "secret-password",
	}, 401, nil)
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{
		Email:    "800003@example.test",
		Password: "secret-password",
		Code:     "123456",
	}, 409, &limitErr)
	if limitErr.Code != "drm_slot_limit" {
		t.Fatalf("expected drm_slot_limit, got %+v", limitErr)
	}
}

func TestUnbindActiveSharePreservationZeroCopyShareAndRangeDelivery(t *testing.T) {
	const (
		primaryDsid uint64 = 800_001
		sourceDsid  uint64 = 800_002
	)
	backend := &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()}
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "800001")
	waitDrmStatus(t, h, wire.DrmReady)

	// Import a bound IPA owned by account 800002 with account traces in iTunesMetadata.plist.
	sourceIpa := detailsAndBoundIpaFixture(t, "com.example.stage4", "Stage4 App", uint32(sourceDsid), 5, modelKeyForTestAccount(sourceDsid), "owner800002@example.test")
	pkgId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "stage4.ipa", sourceIpa), 201)

	// Preflight before acquiring source key -> bound, cannot unbind, with accountHint.
	var preBefore wire.SharePreflight
	h.request(t, "POST", "/api/shares/preflight", wire.Selection{Ids: []string{pkgId}}, 200, &preBefore)
	if len(preBefore.Items) != 1 || preBefore.Items[0].FairPlay != wire.PreflightBound ||
		preBefore.Items[0].CanUnbind || !strings.Contains(preBefore.Items[0].AccountHint, "owner800002@example.test") {
		t.Fatalf("unexpected preflight before key: %+v", preBefore.Items)
	}

	// Start an active share BEFORE unbinding (as-is delivery).
	var shareOld wire.Share
	h.request(t, "POST", "/api/shares", wire.ShareRequest{Ids: []string{pkgId}}, 201, &shareOld)

	// Acquire source key 800002 via one-time login.
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{Email: "800002@example.test", Password: "pw"}, 401, nil)
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{Email: "800002@example.test", Password: "pw", Code: "123456"}, 200, nil)

	// Preflight now reports CanUnbind == true.
	var preAfter wire.SharePreflight
	h.request(t, "POST", "/api/shares/preflight", wire.Selection{Ids: []string{pkgId}}, 200, &preAfter)
	if !preAfter.Items[0].CanUnbind {
		t.Fatalf("expected CanUnbind true after acquiring source key: %+v", preAfter.Items[0])
	}

	// Unbind -> removes .sinf, cleans iTunesMetadata.plist, writes AppleseumManifest.json at tail, updates privacy=clean.
	var details wire.PackageDetails
	h.request(t, "POST", "/api/library/unbind/"+pkgId, nil, 200, &details)
	if details.FairPlay.Sinf != wire.SinfAbsent || details.FairPlay.PortableManifest != wire.PortableValid ||
		details.FairPlay.Privacy != wire.FilePrivacyClean || details.FairPlay.Metadata != wire.MetadataCatalog ||
		len(details.Sinfs) != 0 {
		t.Fatalf("unexpected details after unbind: %+v %+v", details.FairPlay, details.Sinfs)
	}

	// The PREVIOUSLY ACTIVE share must STILL serve the preserved original .sinf (800002) and NOT AppleseumManifest.json!
	oldIpa := fetchBytes(t, h.client, h.dist.URL+"/packages/"+shareOld.Id+"/"+pkgId+".ipa")
	checkArchiveSinfAndNoManifest(t, oldIpa, uint32(sourceDsid), 5, modelKeyForTestAccount(sourceDsid), false)

	// Stop old share, start new share targeting primary account 800001 -> zero-copy overlay synthesizes .sinf for 800001!
	h.request(t, "POST", "/api/shares/stop", wire.Selection{Ids: []string{shareOld.Id}}, 204, nil)
	var shareNew wire.Share
	h.request(t, "POST", "/api/shares", wire.ShareRequest{Ids: []string{pkgId}, TargetDsid: "800001"}, 201, &shareNew)

	manifestXml := fetchBytes(t, h.client, h.dist.URL+"/manifests/"+shareNew.Id+".plist")
	if !bytes.Contains(manifestXml, []byte(pkgId+".ipa")) {
		t.Fatalf("manifest missing package URL: %s", string(manifestXml))
	}

	ipaUrl := h.dist.URL + "/packages/" + shareNew.Id + "/" + pkgId + ".ipa"
	newIpa := fetchBytes(t, h.client, ipaUrl)
	checkArchiveSinfAndNoManifest(t, newIpa, uint32(primaryDsid), 5, modelKeyForTestAccount(primaryDsid), true)

	// Verify HEAD Content-Length and HTTP Range 206 Partial Content match full GET byte-for-byte.
	headReq, _ := http.NewRequest("HEAD", ipaUrl, nil)
	headResp, err := h.client.Do(headReq)
	if err != nil || headResp.StatusCode != 200 || headResp.ContentLength != int64(len(newIpa)) {
		t.Fatalf("HEAD overlay mismatch: status=%d len=%d want=%d err=%v", headResp.StatusCode, headResp.ContentLength, len(newIpa), err)
	}
	headResp.Body.Close()

	rangeReq, _ := http.NewRequest("GET", ipaUrl, nil)
	rangeReq.Header.Set("Range", "bytes=0-127")
	rangeResp, err := h.client.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	part, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if rangeResp.StatusCode != 206 || !bytes.Equal(part, newIpa[:128]) {
		t.Fatalf("Range 0-127 mismatch: status=%d len=%d", rangeResp.StatusCode, len(part))
	}
	tailStart := len(newIpa) - 200
	tailReq, _ := http.NewRequest("GET", ipaUrl, nil)
	tailReq.Header.Set("Range", "bytes="+stringInt(tailStart)+"-"+stringInt(len(newIpa)-1))
	tailResp, err := h.client.Do(tailReq)
	if err != nil {
		t.Fatal(err)
	}
	tailPart, _ := io.ReadAll(tailResp.Body)
	tailResp.Body.Close()
	if tailResp.StatusCode != 206 || !bytes.Equal(tailPart, newIpa[tailStart:]) {
		t.Fatalf("tail Range mismatch: status=%d len=%d", tailResp.StatusCode, len(tailPart))
	}

	// Test two-mode export: portable vs account-bound (single + multi zip) and re-importing portable IPA.
	var expPortable wire.FileExport
	h.request(t, "POST", "/api/library/export", wire.ExportRequest{
		Ids:  []string{pkgId},
		Mode: wire.ExportPortable,
	}, 201, &expPortable)
	portableBytes := fetchBytes(t, h.client, h.http.URL+expPortable.Url)
	zrPort, err := zip.NewReader(bytes.NewReader(portableBytes), int64(len(portableBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if zrPort.File[len(zrPort.File)-1].Name != ipa.PortableManifestFilename {
		t.Fatalf("portable export missing manifest at tail: last=%q", zrPort.File[len(zrPort.File)-1].Name)
	}

	var expAccount wire.FileExport
	h.request(t, "POST", "/api/library/export", wire.ExportRequest{
		Ids:        []string{pkgId},
		Mode:       wire.ExportAccount,
		TargetDsid: "800001",
	}, 201, &expAccount)
	acctBytes := fetchBytes(t, h.client, h.http.URL+expAccount.Url)
	checkArchiveSinfAndNoManifest(t, acctBytes, uint32(primaryDsid), 5, modelKeyForTestAccount(primaryDsid), true)

	// Multi-file account export produces an outer ZIP containing bound nested IPA.
	secondIpa := importFixture(t, "com.example.open", "Open App")
	openId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "open.ipa", secondIpa), 201)
	var expZip wire.FileExport
	h.request(t, "POST", "/api/library/export", wire.ExportRequest{
		Ids:        []string{pkgId, openId},
		Mode:       wire.ExportAccount,
		TargetDsid: "800001",
	}, 201, &expZip)
	outerZip := fetchBytes(t, h.client, h.http.URL+expZip.Url)
	ozr, err := zip.NewReader(bytes.NewReader(outerZip), int64(len(outerZip)))
	if err != nil || len(ozr.File) != 2 {
		t.Fatalf("multi export outer zip failed: %v entries=%d", err, len(ozr.File))
	}
	foundInnerBound := false
	for _, entry := range ozr.File {
		rc, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		innerBytes, _ := io.ReadAll(rc)
		rc.Close()
		if strings.Contains(entry.Name, "Stage4") {
			foundInnerBound = true
			checkArchiveSinfAndNoManifest(t, innerBytes, uint32(primaryDsid), 5, modelKeyForTestAccount(primaryDsid), true)
		}
	}
	if !foundInnerBound {
		t.Fatal("multi export missing Stage4 bound IPA")
	}

	// Re-import portable IPA succeeds.
	reimportedId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "reimport-portable.ipa", portableBytes), 201)
	var reimportedDetails wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+reimportedId, nil, 200, &reimportedDetails)
	if reimportedDetails.FairPlay.PortableManifest != wire.PortableValid || reimportedDetails.FairPlay.Privacy != wire.FilePrivacyClean {
		t.Fatalf("unexpected reimported portable details: %+v", reimportedDetails.FairPlay)
	}

	// Unbinding an IPA with preEncryptOffset + mismatched key fails and rejecting portable import with preEncryptOffset mismatch fails with 400.
	mismatchBound := signedTestSinfPreEncryptMismatchIpa(uint32(primaryDsid), 5, modelKeyForTestAccount(primaryDsid))
	mismatchBoundId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "mismatch-bound.ipa", mismatchBound), 201)
	h.request(t, "POST", "/api/library/unbind/"+mismatchBoundId, nil, 400, nil)

	// Convert the bound mismatch fixture into a portable IPA (where innerKey fails preEncryptOffset) -> import rejected with 400 invalid_ipa.
	badPortable := replaceSinfWithPortableManifest(t, mismatchBound, 5, modelKeyForTestAccount(primaryDsid))
	var badErr struct{ Code string }
	respBad, err := h.client.Do(importRequest(t, h.http.URL, h.csrf, "bad-portable.ipa", badPortable))
	if err != nil {
		t.Fatal(err)
	}
	_ = json.NewDecoder(respBad.Body).Decode(&badErr)
	respBad.Body.Close()
	if respBad.StatusCode != 400 || badErr.Code != "invalid_ipa" {
		t.Fatalf("expected bad portable import 400 invalid_ipa, got %d %+v", respBad.StatusCode, badErr)
	}
}

func stringInt(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [32]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func fetchBytes(t *testing.T, client *http.Client, url string) []byte {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s returned %d", url, resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func checkArchiveSinfAndNoManifest(t *testing.T, archive []byte, user, keyId uint32, modelKey [16]byte, expectZeroSign bool) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	var sinfRaw []byte
	for _, f := range zr.File {
		if f.Name == ipa.PortableManifestFilename {
			t.Fatalf("unexpected %s present in bound archive", ipa.PortableManifestFilename)
		}
		if strings.HasSuffix(f.Name, ".sinf") {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			sinfRaw, _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	if len(sinfRaw) == 0 {
		t.Fatal("missing .sinf in bound archive")
	}
	ok, err := applekit.VerifySinfPriv(sinfRaw, user, keyId, modelKey)
	if err != nil || !ok {
		t.Fatalf("VerifySinfPriv failed for user=%x keyId=%d: ok=%v err=%v", user, keyId, ok, err)
	}
	_ = expectZeroSign
}

func replaceSinfWithPortableManifest(t *testing.T, archive []byte, keyId uint32, modelKey [16]byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	var recipes []ipa.PortableSinfRecipe
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(rc)
		rc.Close()
		if strings.HasSuffix(f.Name, ".sinf") {
			recipe, ok, err := applekit.ExtractSinfRecipeFromKeys(body, 0x000c3501, []applekit.FairPlayKey{{KeyId: keyId, ModelKey: modelKey}})
			if err != nil || !ok {
				t.Fatalf("ExtractSinfRecipeFromKeys: ok=%v err=%v", ok, err)
			}
			recipes = append(recipes, ipa.PortableSinfRecipe{
				SinfPath:  f.Name,
				InnerKey:  bytes.Clone(recipe.InnerKey[:]),
				InnerIviv: bytes.Clone(recipe.InnerIviv[:]),
				Righ:      bytes.Clone(recipe.Righ),
			})
			recipe.Clear()
			continue
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(body)
	}
	manifestBytes, err := ipa.EncodePortableManifest(recipes)
	if err != nil {
		t.Fatal(err)
	}
	w, err := zw.Create(ipa.PortableManifestFilename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(manifestBytes)
	_ = zw.Close()
	return out.Bytes()
}

func detailsAndBoundIpaFixture(t *testing.T, bundle, name string, user, keyId uint32, modelKey [16]byte, appleId string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(path string, body []byte) {
		w, _ := zw.Create(path)
		_, _ = w.Write(body)
	}
	infoBytes, _ := plist.Marshal(map[string]string{
		"CFBundleIdentifier":         bundle,
		"CFBundleVersion":            "1",
		"CFBundleShortVersionString": "1.0",
		"MinimumOSVersion":           "16.0",
		"CFBundleExecutable":         "MainExec",
		"CFBundleDisplayName":        name,
	}, plist.BinaryFormat)
	metaBytes, _ := plist.Marshal(map[string]any{
		"itemId":  int64(777),
		"appleId": appleId,
	}, plist.XMLFormat)
	var noise [8]byte
	_, _ = rand.Read(noise[:])
	_ = noise
	writeEntry("Payload/Test.app/Info.plist", infoBytes)
	writeEntry("Payload/Test.app/MainExec", adHocEncryptedMacho(bundle))
	writeEntry("iTunesMetadata.plist", metaBytes)
	writeEntry("Payload/Test.app/SC_Info/MainExec.sinf", validEncryptedSinf(user, keyId, modelKey))
	_ = zw.Close()
	return buf.Bytes()
}

func TestUnbindCleansAccountMetadataWithoutSinfOrDrmKey(t *testing.T) {
	backend := &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()}
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "800001")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(path string, body []byte) {
		w, err := zw.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	infoBytes, _ := plist.Marshal(map[string]string{
		"CFBundleIdentifier":         "com.example.metaonly",
		"CFBundleVersion":            "1",
		"CFBundleShortVersionString": "1.0",
		"MinimumOSVersion":           "16.0",
		"CFBundleExecutable":         "MainExec",
		"CFBundleDisplayName":        "MetaOnly",
	}, plist.BinaryFormat)
	metaBytes, _ := plist.Marshal(map[string]any{
		"itemId":  int64(777),
		"appleId": "leaked@example.test",
	}, plist.XMLFormat)
	plainMacho := make([]byte, 32)
	copy(plainMacho[:4], []byte{0xcf, 0xfa, 0xed, 0xfe})
	writeEntry("Payload/Test.app/Info.plist", infoBytes)
	writeEntry("Payload/Test.app/MainExec", plainMacho)
	writeEntry("iTunesMetadata.plist", metaBytes)
	_ = zw.Close()

	pkgId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "meta-only.ipa", buf.Bytes()), 201)

	var before wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+pkgId, nil, 200, &before)
	if before.FairPlay.Privacy != wire.FilePrivacyAccountData || before.FairPlay.Metadata != wire.MetadataAccount {
		t.Fatalf("expected account metadata privacy before clean, got %+v", before.FairPlay)
	}

	var after wire.PackageDetails
	h.request(t, "POST", "/api/library/unbind/"+pkgId, nil, 200, &after)
	if after.FairPlay.Privacy != wire.FilePrivacyClean || after.FairPlay.Metadata != wire.MetadataCatalog || after.FairPlay.AccountHint != "" {
		t.Fatalf("expected clean catalog metadata after unbind without SINF, got %+v", after.FairPlay)
	}
}

func TestShareReportsTargetAccountAndAllowsDifferentTargets(t *testing.T) {
	backend := &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()}
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "800001")
	waitDrmStatus(t, h, wire.DrmReady)

	raw := detailsAndBoundIpaFixture(t, "com.example.targets", "Targets App", uint32(800_001), 5, modelKeyForTestAccount(800_001), "800001@example.test")
	pkgId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "bound.ipa", raw), 201)
	h.request(t, "POST", "/api/library/unbind/"+pkgId, nil, 200, nil)

	// Add second account key into the keyring (requires 2FA first in test backend).
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{
		Email: "800002@example.test", Password: "secret-password",
	}, 401, nil)
	h.request(t, "POST", "/api/drm-keys/one-time-login", wire.OneTimeDrmLoginRequest{
		Email: "800002@example.test", Password: "secret-password", Code: "123456",
	}, 200, nil)

	var shareA wire.Share
	h.request(t, "POST", "/api/shares", wire.ShareRequest{
		Ids: []string{pkgId}, TargetDsid: "800001",
	}, 201, &shareA)
	if shareA.TargetAccount != "800001@example.test; 0x000c3501" {
		t.Fatalf("unexpected shareA TargetAccount: %q", shareA.TargetAccount)
	}

	var fetchedA wire.Share
	h.request(t, "GET", "/api/shares/"+shareA.Id, nil, 200, &fetchedA)
	if fetchedA.TargetAccount != shareA.TargetAccount {
		t.Fatalf("GET share TargetAccount mismatch: got %q want %q", fetchedA.TargetAccount, shareA.TargetAccount)
	}

	var page wire.SharePage
	h.request(t, "GET", "/api/shares?limit=10", nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].TargetAccount != shareA.TargetAccount {
		t.Fatalf("GET shares list TargetAccount mismatch: %+v", page.Items)
	}

	// Sharing the same portable package for another target account succeeds concurrently.
	var shareB wire.Share
	h.request(t, "POST", "/api/shares", wire.ShareRequest{
		Ids: []string{pkgId}, TargetDsid: "800002",
	}, 201, &shareB)
	if shareB.TargetAccount != "800002@example.test; 0x000c3502" {
		t.Fatalf("unexpected shareB TargetAccount: %q", shareB.TargetAccount)
	}

	// Repeating the share for the same target account still returns sharing_duplicate (409).
	h.request(t, "POST", "/api/shares", wire.ShareRequest{
		Ids: []string{pkgId}, TargetDsid: "800001",
	}, 409, nil)
}

func rewriteAsLegacyUnnormalizedZip(t *testing.T, path string) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Store})
		if err != nil {
			zr.Close()
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			zr.Close()
			t.Fatal(err)
		}
	}
	zr.Close()
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	needsNorm, err := ipa.NeedsZipNormalization(path)
	if err != nil || !needsNorm {
		t.Fatalf("expected legacy archive %s to require normalization, got (%v, %v)", path, needsNorm, err)
	}
}

func assertArchiveBytesNormalized(t *testing.T, name string, raw []byte) {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	needsNorm, err := ipa.NeedsZipNormalization(tmp)
	if err != nil || needsNorm {
		t.Fatalf("%s: NeedsZipNormalization = (%v, %v), want (false, nil)", name, needsNorm, err)
	}
}

func TestLegacyUnnormalizedIpaAutoNormalizesOnShareAndExport(t *testing.T) {
	const dsid uint64 = 800_001
	dataDir := t.TempDir()
	backend := &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()}
	h := launchDrmHarness(t, dataDir, false, backend)
	defer h.close()

	h.login(t, "800001")
	waitDrmStatus(t, h, wire.DrmReady)

	boundRaw := detailsAndBoundIpaFixture(t, "com.example.legacy", "Legacy App", uint32(dsid), 5, modelKeyForTestAccount(dsid), "800001@example.test")
	portableId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "legacy-bound.ipa", boundRaw), 201)
	h.request(t, "POST", "/api/library/unbind/"+portableId, nil, 200, nil)

	openId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "legacy-open.ipa", importFixture(t, "com.example.open", "Open App")), 201)

	portablePath := packageDiskPath(t, dataDir, portableId)
	openPath := packageDiskPath(t, dataDir, openId)
	rewriteAsLegacyUnnormalizedZip(t, portablePath)
	rewriteAsLegacyUnnormalizedZip(t, openPath)

	var share wire.Share
	h.request(t, "POST", "/api/shares", wire.ShareRequest{
		Ids:        []string{portableId},
		TargetDsid: "800001",
	}, 201, &share)

	portablePath = packageDiskPath(t, dataDir, portableId)
	needsNorm, err := ipa.NeedsZipNormalization(portablePath)
	if err != nil || needsNorm {
		t.Fatalf("after share, on-disk portable IPA NeedsZipNormalization = (%v, %v), want (false, nil)", needsNorm, err)
	}
	delivered := fetchBytes(t, h.client, h.dist.URL+"/packages/"+share.Id+"/"+portableId+".ipa")
	assertArchiveBytesNormalized(t, "shared-overlay.ipa", delivered)
	checkArchiveSinfAndNoManifest(t, delivered, uint32(dsid), 5, modelKeyForTestAccount(dsid), true)

	h.request(t, "POST", "/api/shares/stop", wire.Selection{Ids: []string{share.Id}}, 204, nil)
	rewriteAsLegacyUnnormalizedZip(t, portablePath)

	var expPortable wire.FileExport
	h.request(t, "POST", "/api/library/export", wire.ExportRequest{
		Ids:  []string{portableId},
		Mode: wire.ExportPortable,
	}, 201, &expPortable)
	portablePath = packageDiskPath(t, dataDir, portableId)
	needsNorm, err = ipa.NeedsZipNormalization(portablePath)
	if err != nil || needsNorm {
		t.Fatalf("after portable export, on-disk portable IPA NeedsZipNormalization = (%v, %v), want (false, nil)", needsNorm, err)
	}
	portableBytes := fetchBytes(t, h.client, h.http.URL+expPortable.Url)
	assertArchiveBytesNormalized(t, "exported-portable.ipa", portableBytes)
	zrPort, err := zip.NewReader(bytes.NewReader(portableBytes), int64(len(portableBytes)))
	if err != nil || len(zrPort.File) == 0 || zrPort.File[len(zrPort.File)-1].Name != ipa.PortableManifestFilename {
		t.Fatalf("portable export missing manifest at tail: err=%v files=%d", err, len(zrPort.File))
	}

	var expOpen wire.FileExport
	h.request(t, "POST", "/api/library/export", wire.ExportRequest{
		Ids:  []string{openId},
		Mode: wire.ExportPortable,
	}, 201, &expOpen)
	openPath = packageDiskPath(t, dataDir, openId)
	needsNorm, err = ipa.NeedsZipNormalization(openPath)
	if err != nil || needsNorm {
		t.Fatalf("after open export, on-disk open IPA NeedsZipNormalization = (%v, %v), want (false, nil)", needsNorm, err)
	}
	openBytes := fetchBytes(t, h.client, h.http.URL+expOpen.Url)
	assertArchiveBytesNormalized(t, "exported-open.ipa", openBytes)
}
