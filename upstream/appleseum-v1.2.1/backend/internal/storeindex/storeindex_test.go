package storeindex

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEncodeDecodeV2RoundTripAndInvariants(t *testing.T) {
	iconA, pngA := makeTestIcon(t, color.NRGBA{R: 0x10, G: 0x80, B: 0xf0, A: 0xff})
	iconB, pngB := makeTestIcon(t, color.NRGBA{R: 0xe0, G: 0x30, B: 0x40, A: 0xff})
	iconProd, pngProd := makeTestIcon(t, color.NRGBA{R: 0x20, G: 0xc0, B: 0x50, A: 0xff})

	prodId := NewProductId()
	tagId := NewTagId()

	idx := Index{
		Version: FormatVersion,
		Store: StoreMeta{
			Id:          DefStoreId,
			Name:        DefStoreName,
			Description: DefStoreDescription,
			Homepage:    DefStoreHomepage,
			FilesUrl:    DefStoreFilesUrl,
		},
		ReleaseId:   "2026-12-09-001",
		IconsSha256: repeatHex("fe", sha256HexLen),
		Categories: []Category{
			{
				Id:      "finance",
				Name:    LocalizedText{"en": "Banks & Finance", "ru": "Банки и финансы"},
				Aliases: []string{"Banks"},
			},
		},
		Tags: []Tag{
			{
				Id:      tagId,
				Name:    LocalizedText{"en": "Unlimited", "ru": "Безлимит"},
				Aliases: []string{"Unlimited"},
				Color:   TagColorAmber,
				Weight:  50,
			},
		},
		Products: []Product{
			{
				Id:         prodId,
				Name:       "Alpha Bank",
				Aliases:    []string{"АБ", "Alpha"},
				Icon:       iconProd,
				Country:    "RU",
				Categories: []string{"finance"},
				Tags:       []string{tagId},
			},
		},
		Bundles: []Bundle{
			{
				Id:            "ru.alpha.clone",
				ProductId:     prodId,
				AppStoreId:    647_812_345,
				Name:          "Alpha Clone",
				Aliases:       []string{"Alpha Clone Alt"},
				DeveloperName: "Clone LLC",
				DeveloperId:   9_999,
				Icon:          iconB,
				Country:       "ru",
				Categories:    []string{"finance"},
				Tags:          []string{tagId},
				Versions: []Version{
					{
						Version: "15.2.0",
						Build:   "1502",
						MinOs:   "15.0",
						CdHash:  repeatHex("aa", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/ru.alpha.clone-15.2.0-1502-bbbbbbbb.ipa",
							Size:   12_345_678,
							Sha256: repeatHex("bb", sha256HexLen),
						},
					},
					{
						Version:    "15.10.0",
						Build:      "1510",
						MinOs:      "15.0",
						ReleasedAt: "2026-12-08T10:00:00+03:00",
						CdHash:     repeatHex("cc", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/ru.alpha.clone-15.10.0-1510-dddddddd.ipa",
							Size:   12_345_999,
							Sha256: repeatHex("dd", sha256HexLen),
						},
					},
				},
			},
			{
				Id:   "com.example.alpha",
				Name: "Alpha App",
				Icon: iconA,
				Versions: []Version{
					{
						Version: "1.10",
						Build:   "0123",
						MinOs:   "15.0",
						CdHash:  repeatHex("11", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/com.example.alpha-1.10-0123-22222222.ipa",
							Size:   84_934_656,
							Sha256: repeatHex("22", sha256HexLen),
						},
					},
				},
			},
		},
	}

	iconsZip, iconsFile, err := BuildIconsZip(
		map[string][]byte{
			iconA:    pngA,
			iconB:    pngB,
			iconProd: pngProd,
		},
		ReferencedIcons(idx),
	)
	if err != nil {
		t.Fatal(err)
	}
	idx.IconsSha256 = iconsFile.Sha256

	zip1, yaml1, err := BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}
	zip2, yaml2, err := BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(yaml1, yaml2) {
		t.Fatal("EncodeYaml is not byte-deterministic")
	}
	if !bytes.Equal(zip1, zip2) {
		t.Fatal("BuildIndexZip is not byte-deterministic")
	}

	yamlText := string(yaml1)
	for _, want := range []string{
		"version: 2",
		`iconsSha256: "`,
		`version: "1.10"`,
		`build: "0123"`,
		`minOs: "15.0"`,
		"  - id: \"finance\"\n    name:\n      en: \"Banks & Finance\"\n      ru: \"Банки и финансы\"\n    aliases: [\"Banks\"]",
		`developerName: "Clone LLC"`,
		"developerId: 9999",
		"appStoreId: 647812345",
		`releasedAt: "2026-12-08T07:00:00Z"`,
	} {
		if !strings.Contains(yamlText, want) {
			t.Fatalf("expected %q in YAML:\n%s", want, yamlText)
		}
	}

	decoded, rawYaml, err := ReadIndexZipRaw(zip1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawYaml, yaml1) {
		t.Fatalf("expected raw YAML match")
	}
	if decoded.Bundles[0].Id != "com.example.alpha" || decoded.Bundles[1].Id != "ru.alpha.clone" {
		t.Fatalf("bundles not sorted by id: %+v", decoded.Bundles)
	}
	if decoded.Products[0].Country != "ru" || decoded.Bundles[1].Country != "ru" {
		t.Fatalf("expected lowercase country normalization, got prod=%q bundle=%q", decoded.Products[0].Country, decoded.Bundles[1].Country)
	}
	if _, foundIdx, ok := FindBundle(decoded, "ru.alpha.clone"); !ok || foundIdx != 1 {
		t.Fatalf("FindBundle failed: ok=%v idx=%d", ok, foundIdx)
	}

	unpackedIcons, err := ReadIconsZip(iconsZip)
	if err != nil {
		t.Fatal(err)
	}
	if len(unpackedIcons) != 3 || !bytes.Equal(unpackedIcons[iconProd], pngProd) {
		t.Fatalf("icons.zip round-trip mismatch: len=%d", len(unpackedIcons))
	}
}

func TestProjectV1ProjectionAndV2ForwardCompat(t *testing.T) {
	iconB, _ := makeTestIcon(t, color.NRGBA{R: 0xe0, G: 0x30, B: 0x40, A: 0xff})
	prodId := NewProductId()
	badgeTagId := NewTagId()

	idx := Index{
		Version:     FormatVersion,
		Store:       StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId:   "2026-12-09-001",
		IconsSha256: repeatHex("ab", sha256HexLen),
		Categories:  []Category{{Id: "banks", Name: LocalizedText{"en": "Banks", "ru": "Банки"}}},
		Tags: []Tag{
			{Id: badgeTagId, Name: LocalizedText{"en": "Featured"}, Color: TagColorPurple, Weight: 99, Aliases: []string{"Feat"}},
		},
		Products: []Product{
			{Id: prodId, Name: "Т-Банк", Aliases: []string{"Тинькофф"}, Country: "ru", Categories: []string{"banks"}, Tags: []string{badgeTagId}},
		},
		Bundles: []Bundle{
			{
				Id:            "com.tinkoff.clone",
				ProductId:     prodId,
				AppStoreId:    123_456,
				Name:          "Clone App",
				DeveloperName: "Clone Dev",
				DeveloperId:   777,
				Icon:          iconB,
				Country:       "ru",
				Categories:    []string{"banks"},
				Tags:          []string{badgeTagId},
				Versions: []Version{
					{
						Version: "1.0",
						Build:   "10",
						CdHash:  repeatHex("11", cdHashHexLen),
						File: AssetFile{
							Path:   "2026-12-09-001/com.tinkoff.clone-1.0-10-11111111.ipa",
							Size:   1_024,
							Sha256: repeatHex("22", sha256HexLen),
						},
					},
				},
			},
		},
	}

	legacyZip, legacyYaml, err := BuildLegacyIndexZip(idx, 4_096)
	if err != nil {
		t.Fatal(err)
	}
	legacyText := string(legacyYaml)
	if !strings.Contains(legacyText, "version: 1") || !strings.Contains(legacyText, `path: "2026-12-09-001/icons.zip"`) {
		t.Fatalf("unexpected v1 YAML header:\n%s", legacyText)
	}
	if !strings.Contains(legacyText, `name: "Т-Банк"`) || strings.Contains(legacyText, "Featured") || strings.Contains(legacyText, "categories:") || strings.Contains(legacyText, "country:") || strings.Contains(legacyText, "color:") {
		t.Fatalf("v1 projection must include only products->tags without color/categories/country/v2-tags:\n%s", legacyText)
	}

	// Legacy v1 archive is written as index.yaml for old clients, and rejected by v2 readers.
	zr, err := zip.NewReader(bytes.NewReader(legacyZip), int64(len(legacyZip)))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != LegacyIndexFilename {
		t.Fatalf("expected single %s entry in legacy zip, err=%v", LegacyIndexFilename, err)
	}
	if _, err := ReadIndexZip(legacyZip); err == nil {
		t.Fatalf("expected ReadIndexZip to reject legacy v1 archive")
	}
	if _, err := DecodeYaml(legacyYaml); !errors.Is(err, ErrLegacyFormatVersion) {
		t.Fatalf("expected ErrLegacyFormatVersion for legacy v1 YAML, got %v", err)
	}

	v2Yaml, err := EncodeYaml(idx)
	if err != nil {
		t.Fatal(err)
	}
	// Future version 3 returns ErrUnsupportedVersion.
	rawV3 := bytes.Replace(v2Yaml, []byte("version: 2"), []byte("version: 3"), 1)
	if _, err := DecodeYaml(rawV3); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion for version 3, got %v", err)
	}

	// Unknown optional fields in v2 YAML are ignored cleanly for forward compatibility.
	rawWithFuture := bytes.Replace(v2Yaml, []byte(`build: "10"`), []byte("build: \"10\"\n        futureField: true"), 1)
	decodedFuture, err := DecodeYaml(rawWithFuture)
	if err != nil {
		t.Fatal(err)
	}
	if decodedFuture.Bundles[0].DeveloperName != "Clone Dev" {
		t.Fatalf("unexpected decoded v2 index with futureField: %+v", decodedFuture)
	}
}

func TestVersionsSortedByReleasedAtDescThenNatural(t *testing.T) {
	idx := Index{
		Version:   FormatVersion,
		Store:     StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId: "2026-12-09-001",
		Bundles: []Bundle{
			{
				Id:   "com.example.mimic",
				Name: "Mimic",
				Versions: []Version{
					// Higher version number, older release date -> should sort AFTER newest releasedAt.
					{
						Version:    "9.0.0",
						Build:      "900",
						ReleasedAt: "2026-12-01T10:00:00Z",
						CdHash:     repeatHex("a1", cdHashHexLen),
						File:       AssetFile{Path: "2026-12-09-001/a.ipa", Size: 100, Sha256: repeatHex("b1", sha256HexLen)},
					},
					// Empty releasedAt -> always after dated versions.
					{
						Version: "12.0.0",
						Build:   "1200",
						CdHash:  repeatHex("a3", cdHashHexLen),
						File:    AssetFile{Path: "2026-12-09-001/c.ipa", Size: 100, Sha256: repeatHex("b3", sha256HexLen)},
					},
					// Newer mimicry with lower semver -> MUST be first.
					{
						Version:    "2.18.1",
						Build:      "2181",
						ReleasedAt: "2026-12-08T10:00:00Z",
						CdHash:     repeatHex("a2", cdHashHexLen),
						File:       AssetFile{Path: "2026-12-09-001/b.ipa", Size: 100, Sha256: repeatHex("b2", sha256HexLen)},
					},
				},
			},
		},
	}

	Canonicalize(&idx)
	vers := idx.Bundles[0].Versions
	if vers[0].Version != "2.18.1" || vers[1].Version != "9.0.0" || vers[2].Version != "12.0.0" {
		t.Fatalf("unexpected version sort order: %+v", vers)
	}
}

func TestV2OpsCategoriesProductsTagsBundlesAndReleaseNotes(t *testing.T) {
	now := time.Date(2_026, time.December, 9, 15, 0, 0, 0, time.UTC)
	if got := NextReleaseId(now, nil); got != "2026-12-09-001" {
		t.Fatalf("NextReleaseId empty = %q", got)
	}
	if got := NextReleaseId(now, []string{"2026-12-08-004", "2026-12-09-001", "2026-12-09-003"}); got != "2026-12-09-004" {
		t.Fatalf("NextReleaseId seq = %q", got)
	}
	if !ValidCategoryId("social-networks") || ValidCategoryId("-bad") || ValidCategoryId("Bad") {
		t.Fatal("unexpected ValidCategoryId behavior")
	}
	if !ValidCountryCode("ru") || ValidCountryCode("RU") || ValidCountryCode("rus") {
		t.Fatal("unexpected ValidCountryCode behavior")
	}

	iconNew, _ := makeTestIcon(t, color.NRGBA{R: 0x01, G: 0x02, B: 0x03, A: 0xff})
	iconOld, _ := makeTestIcon(t, color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff})

	idx := Index{
		Version:   FormatVersion,
		Store:     StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId: "2026-12-08-001",
		Bundles:   []Bundle{},
	}

	vOld := Version{
		Version:    "1.0",
		Build:      "10",
		ReleasedAt: "2026-12-01T00:00:00Z",
		CdHash:     repeatHex("a1", cdHashHexLen),
		File:       AssetFile{Path: "2026-12-01-001/com.example.app-1.0-10-11111111.ipa", Size: 1_000, Sha256: repeatHex("11", sha256HexLen)},
	}
	vNew := Version{
		Version:    "2.0",
		Build:      "20",
		ReleasedAt: "2026-12-05T00:00:00Z",
		CdHash:     repeatHex("a2", cdHashHexLen),
		File:       AssetFile{Path: "2026-12-08-001/com.example.app-2.0-20-22222222.ipa", Size: 2_000, Sha256: repeatHex("22", sha256HexLen)},
	}

	UpsertVersion(&idx, Bundle{Id: "com.example.app", Name: "New Name", AppStoreId: 200, DeveloperName: "New Dev", Icon: iconNew}, vNew)
	UpsertVersion(&idx, Bundle{Id: "com.example.app", Name: "Old Name", AppStoreId: 100, Icon: iconOld}, vOld)
	if idx.Bundles[0].Name != "New Name" || idx.Bundles[0].Icon != iconNew || idx.Bundles[0].Versions[0].Version != "2.0" {
		t.Fatalf("unexpected UpsertVersion state: %+v", idx.Bundles[0])
	}

	RetagDraft(&idx, "2026-12-08-001", "2026-12-09-001")
	if idx.ReleaseId != "2026-12-09-001" || idx.Bundles[0].Versions[0].File.Path != "2026-12-09-001/com.example.app-2.0-20-22222222.ipa" {
		t.Fatalf("RetagDraft failed: %+v", idx)
	}
	if idx.Bundles[0].Versions[1].File.Path != "2026-12-01-001/com.example.app-1.0-10-11111111.ipa" {
		t.Fatalf("RetagDraft modified historical version path: %s", idx.Bundles[0].Versions[1].File.Path)
	}

	// Category create + slug rename + membership sync + delete cleanup.
	if _, err := SaveCategory(&idx, "", "finance", LocalizedText{"en": "Finance", "ru": "Финансы"}, []string{"Money"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	tag1, err := SaveTag(&idx, "", LocalizedText{"en": "Russian", "ru": "Русский"}, nil, TagColorBlue, 10, nil, []string{"com.example.app"})
	if err != nil {
		t.Fatal(err)
	}
	prod1, err := SaveProduct(&idx, "", "Example Product", []string{"ExProd"}, iconNew, "RU", []string{"finance"}, []string{tag1.Id}, []string{"com.example.app"})
	if err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.ProductId != prod1.Id {
		t.Fatalf("expected SaveProduct to link bundle, got %q", b.ProductId)
	}
	if _, err := SaveCategory(&idx, "finance", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := FindProduct(idx, prod1.Id); !slices.Equal(p.Categories, []string{"banks"}) {
		t.Fatalf("expected SaveCategory rename to update product ref, got %v", p.Categories)
	}
	// Cannot attach a bundle already assigned to a product, and cannot detach a product's last category.
	if _, err := SaveCategory(&idx, "banks", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, nil, nil, []string{"com.example.app"}); !errors.Is(err, ErrBundleAssignedToProduct) {
		t.Fatalf("expected ErrBundleAssignedToProduct, got %v", err)
	}
	if _, err := SaveCategory(&idx, "banks", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, nil, []string{}, nil); !errors.Is(err, ErrCategoryRequiredByProducts) {
		t.Fatalf("expected ErrCategoryRequiredByProducts on detach, got %v", err)
	}
	if _, err := DeleteCategory(&idx, "banks"); !errors.Is(err, ErrCategoryRequiredByProducts) {
		t.Fatalf("expected ErrCategoryRequiredByProducts on delete, got %v", err)
	}
	// Assigning a product clears bundle country/categories/aliases, while preserving name/tags/description.
	desc := LocalizedText{"ru": "Нужна активация:\n[Активировать](logistin://common-host/facadeHost?qr=123)"}
	if err := UpdateBundleMeta(&idx, "com.example.app", prod1.Id, "Renamed Bundle", "KZ", []string{"banks"}, []string{tag1.Id}, []string{"Alias"}, desc); err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.Country != "" || len(b.Categories) != 0 || len(b.Aliases) != 0 || b.Name != "Renamed Bundle" || !b.Description.Equal(desc) {
		t.Fatalf("unexpected UpdateBundleMeta result with product: %+v", b)
	}
	// Standalone bundle keeps country/categories/aliases/description.
	if err := UpdateBundleMeta(&idx, "com.example.app", "", "Renamed Bundle", "KZ", []string{"banks"}, []string{tag1.Id}, []string{"Alias"}, desc); err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.Country != "kz" || !slices.Equal(b.Categories, []string{"banks"}) || !slices.Equal(b.Aliases, []string{"Alias"}) {
		t.Fatalf("unexpected UpdateBundleMeta standalone result: %+v", b)
	}
	// Re-link bundle to product via SaveProduct and verify roundtrip + EntityChanges.
	if _, err := SaveProduct(&idx, prod1.Id, "Example Product", []string{"ExProd"}, iconNew, "RU", []string{"banks"}, []string{tag1.Id}, []string{"com.example.app"}); err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.ProductId != prod1.Id || b.Country != "" || len(b.Categories) != 0 || len(b.Aliases) != 0 || !b.Description.Equal(desc) {
		t.Fatalf("expected SaveProduct to clear bundle country/categories/aliases while keeping description: %+v", b)
	}
	rawYaml, err := EncodeYaml(idx)
	if err != nil {
		t.Fatal(err)
	}
	decodedIdx, err := DecodeYaml(rawYaml)
	if err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(decodedIdx, "com.example.app"); !b.Description.Equal(desc) {
		t.Fatalf("description roundtrip mismatch: got %+v, want %+v", b.Description, desc)
	}

	diff := ComputeDiff(nil, idx)
	notes := FormatReleaseNotes(idx, nil, diff)
	for _, want := range []string{
		"Release `2026-12-09-001` — 1 bundle (2 versions total).",
		"### Bundles added — 1 bundle (2 versions)",
		"\\[Example Product]: `com.example.app`",
		"### Products added — 1 product",
		"### Categories added — 1 category",
		"### Tags added — 1 tag",
	} {
		if !strings.Contains(notes, want) {
			t.Fatalf("missing %q in notes:\n%s", want, notes)
		}
	}
	if strings.Contains(notes, "Example Product, Russian") {
		t.Fatalf("did not expect tag name in bundle label:\n%s", notes)
	}
	updatedNotes := FormatReleaseNotes(idx, nil, ReleaseDiff{BundlesUpdated: []string{"com.example.app"}})
	if !strings.Contains(updatedNotes, "- \\[Example Product]: `com.example.app`\n") {
		t.Fatalf("expected escaped product label in Bundles updated:\n%s", updatedNotes)
	}

	// Required product fields and second product conflict.
	if _, err := SaveProduct(&idx, "", "", nil, "", "", nil, nil, nil); !errors.Is(err, ErrInvalidProduct) {
		t.Fatalf("expected ErrInvalidProduct, got %v", err)
	} else {
		var pErr *ProductValidationError
		if !errors.As(err, &pErr) || !slices.Equal(pErr.MissingFields, []string{"name", "icon", "country", "categories"}) {
			t.Fatalf("unexpected ProductValidationError: %+v", pErr)
		}
	}
	if _, err := SaveProduct(&idx, "", "Another Product", nil, iconNew, "RU", []string{"banks"}, nil, []string{"com.example.app"}); !errors.Is(err, ErrBundleAssignedToProduct) {
		t.Fatalf("expected ErrBundleAssignedToProduct for second product, got %v", err)
	}

	if _, err := DeleteProduct(&idx, prod1.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteCategory(&idx, "banks"); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteTag(&idx, tag1.Id); err != nil {
		t.Fatal(err)
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.ProductId != "" || len(b.Categories) != 0 || len(b.Tags) != 0 {
		t.Fatalf("expected delete cascades to clear refs on bundle, got %+v", b)
	}
	if _, ok := RemoveVersion(&idx, "com.example.app", vNew.CdHash, func(v Version) *Bundle {
		return &Bundle{Name: "Old Name", AppStoreId: 100}
	}); !ok {
		t.Fatal("RemoveVersion failed")
	}
	if b, _, _ := FindBundle(idx, "com.example.app"); b.Name != "Old Name" || b.AppStoreId != 100 {
		t.Fatalf("expected metadata refreshed from remaining version, got %+v", b)
	}
	if removed, ok := DeleteBundle(&idx, "com.example.app"); !ok || removed.Id != "com.example.app" || len(idx.Bundles) != 0 {
		t.Fatalf("expected DeleteBundle to remove bundle, ok=%v removed=%+v remaining=%d", ok, removed, len(idx.Bundles))
	}
	if _, ok := DeleteBundle(&idx, "com.example.app"); ok {
		t.Fatal("expected DeleteBundle on missing bundle to return false")
	}
}

func TestSaveCategoryWithLegacyProductOwnedBundles(t *testing.T) {
	iconName, _ := makeTestIcon(t, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	prodId := NewProductId()
	idx := Index{
		Version: FormatVersion,
		Categories: []Category{
			{Id: "finance", Name: LocalizedText{"en": "Finance", "ru": "Финансы"}},
		},
		Products: []Product{
			{Id: prodId, Name: "Bank", Icon: iconName, Country: "ru", Categories: []string{"finance"}},
		},
		Bundles: []Bundle{
			// Legacy index entry carrying both productId and own categories.
			{Id: "com.legacy.app", ProductId: prodId, Name: "Legacy App", Categories: []string{"finance"}},
			// Product-owned bundle without direct category membership.
			{Id: "com.clean.app", ProductId: prodId, Name: "Clean App"},
		},
	}

	// Updating category text/aliases with existing legacy bundle still selected succeeds.
	if _, err := SaveCategory(&idx, "finance", "finance", LocalizedText{"en": "Finance", "ru": "Финансы и банки"}, []string{"Money"}, []string{prodId}, []string{"com.legacy.app"}); err != nil {
		t.Fatalf("unexpected error editing category text with legacy bundle: %v", err)
	}

	// Newly attaching another product-owned bundle that did not have prevId is still rejected.
	if _, err := SaveCategory(&idx, "finance", "finance", LocalizedText{"en": "Finance", "ru": "Финансы и банки"}, []string{"Money"}, []string{prodId}, []string{"com.legacy.app", "com.clean.app"}); !errors.Is(err, ErrBundleAssignedToProduct) {
		t.Fatalf("expected ErrBundleAssignedToProduct when attaching clean product-owned bundle, got %v", err)
	}

	// Renaming category slug updates both product and legacy bundle references.
	if _, err := SaveCategory(&idx, "finance", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, []string{"Money"}, []string{prodId}, []string{"com.legacy.app"}); err != nil {
		t.Fatalf("unexpected error renaming category with legacy bundle: %v", err)
	}
	if p, _, _ := FindProduct(idx, prodId); !slices.Equal(p.Categories, []string{"banks"}) {
		t.Fatalf("expected product categories updated to [banks], got %v", p.Categories)
	}
	if b, _, _ := FindBundle(idx, "com.legacy.app"); !slices.Equal(b.Categories, []string{"banks"}) {
		t.Fatalf("expected legacy bundle categories updated to [banks], got %v", b.Categories)
	}

	// Detaching the legacy bundle by omitting it from bundleIds succeeds and clears its direct reference.
	if _, err := SaveCategory(&idx, "banks", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, []string{"Money"}, []string{prodId}, []string{}); err != nil {
		t.Fatalf("unexpected error detaching legacy bundle: %v", err)
	}
	if b, _, _ := FindBundle(idx, "com.legacy.app"); len(b.Categories) != 0 {
		t.Fatalf("expected legacy bundle categories cleared, got %v", b.Categories)
	}
}

func TestComputeDiffAndChangesSuppressNoiseOnCategoryRename(t *testing.T) {
	iconName, _ := makeTestIcon(t, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	prodId := NewProductId()
	base := Index{
		Version:   FormatVersion,
		ReleaseId: "2026-12-10-001",
		Categories: []Category{
			{Id: "finance", Name: LocalizedText{"en": "Finance", "ru": "Финансы"}},
			{Id: "payments", Name: LocalizedText{"en": "Payments", "ru": "Платежи"}},
		},
		Products: []Product{
			{
				Id:         prodId,
				Name:       "Alpha Bank",
				Icon:       iconName,
				Country:    "ru",
				Categories: []string{"finance", "payments"},
			},
		},
		Bundles: []Bundle{
			{
				Id:         "com.example.standalone",
				Name:       "Standalone App",
				Country:    "ru",
				Categories: []string{"finance", "payments"},
				Versions: []Version{
					{Version: "1.0", Build: "1", CdHash: "cd-1"},
				},
			},
		},
	}

	// 1. Rename slug only (`finance` -> `banks`): category order in products/bundles shifts,
	//    but neither ProductsUpdated nor BundlesUpdated should be reported.
	slugRenamed := Index{
		Version:    FormatVersion,
		ReleaseId:  "2026-12-11-001",
		Categories: slices.Clone(base.Categories),
		Products:   slices.Clone(base.Products),
		Bundles:    slices.Clone(base.Bundles),
	}
	slugRenamed.Products[0].Categories = slices.Clone(base.Products[0].Categories)
	slugRenamed.Bundles[0].Categories = slices.Clone(base.Bundles[0].Categories)
	if _, err := SaveCategory(&slugRenamed, "finance", "banks", LocalizedText{"en": "Finance", "ru": "Финансы"}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}

	diff1 := ComputeDiff(&base, slugRenamed)
	changes1 := ComputeEntityChanges(&base, slugRenamed)
	if len(diff1.CategoriesAdded) != 0 || len(diff1.CategoriesRemoved) != 0 || !slices.Equal(diff1.CategoriesUpdated, []string{"Finance"}) {
		t.Fatalf("unexpected category diff on slug rename: %+v", diff1)
	}
	if len(diff1.ProductsUpdated) != 0 || len(diff1.BundlesUpdated) != 0 {
		t.Fatalf("expected no ProductsUpdated/BundlesUpdated on category slug rename, got products=%v bundles=%v", diff1.ProductsUpdated, diff1.BundlesUpdated)
	}
	if !slices.Equal(changes1.CategoriesUpdated, []string{"banks"}) || len(changes1.CategoriesAdded) != 0 || len(changes1.ProductsUpdated) != 0 || len(changes1.BundlesUpdated) != 0 {
		t.Fatalf("unexpected entity changes on slug rename: %+v", changes1)
	}
	notes1 := FormatReleaseNotes(slugRenamed, &base, diff1)
	if !strings.Contains(notes1, "### Categories updated — 1 category\n- Finance\n") {
		t.Fatalf("expected Categories updated in release notes:\n%s", notes1)
	}
	if strings.Contains(notes1, "### Products updated") || strings.Contains(notes1, "### Bundles updated") {
		t.Fatalf("did not expect Products/Bundles updated in release notes:\n%s", notes1)
	}

	// 2. Rename both slug and title (`finance` -> `banks` / "Banks") with matching members:
	//    still reports only the updated category.
	bothRenamed := Index{
		Version:    FormatVersion,
		ReleaseId:  "2026-12-11-001",
		Categories: slices.Clone(base.Categories),
		Products:   slices.Clone(base.Products),
		Bundles:    slices.Clone(base.Bundles),
	}
	bothRenamed.Products[0].Categories = slices.Clone(base.Products[0].Categories)
	bothRenamed.Bundles[0].Categories = slices.Clone(base.Bundles[0].Categories)
	if _, err := SaveCategory(&bothRenamed, "finance", "banks", LocalizedText{"en": "Banks", "ru": "Банки"}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	diff2 := ComputeDiff(&base, bothRenamed)
	changes2 := ComputeEntityChanges(&base, bothRenamed)
	if len(diff2.CategoriesAdded) != 0 || len(diff2.CategoriesRemoved) != 0 || !slices.Equal(diff2.CategoriesUpdated, []string{"Banks"}) {
		t.Fatalf("unexpected category diff on slug+title rename: %+v", diff2)
	}
	if len(diff2.ProductsUpdated) != 0 || len(diff2.BundlesUpdated) != 0 {
		t.Fatalf("expected no ProductsUpdated/BundlesUpdated on slug+title rename, got products=%v bundles=%v", diff2.ProductsUpdated, diff2.BundlesUpdated)
	}
	if !slices.Equal(changes2.CategoriesUpdated, []string{"banks"}) || len(changes2.ProductsUpdated) != 0 || len(changes2.BundlesUpdated) != 0 {
		t.Fatalf("unexpected entity changes on slug+title rename: %+v", changes2)
	}

	// 3. Unrelated edit on a bundle alongside a category rename still reports that bundle as updated.
	withBundleEdit := Index{
		Version:    FormatVersion,
		ReleaseId:  "2026-12-11-001",
		Categories: slices.Clone(bothRenamed.Categories),
		Products:   slices.Clone(bothRenamed.Products),
		Bundles:    slices.Clone(bothRenamed.Bundles),
	}
	withBundleEdit.Bundles[0].Name = "Standalone App Renamed"
	diff3 := ComputeDiff(&base, withBundleEdit)
	changes3 := ComputeEntityChanges(&base, withBundleEdit)
	if !slices.Equal(diff3.BundlesUpdated, []string{"com.example.standalone"}) || len(diff3.ProductsUpdated) != 0 {
		t.Fatalf("expected only edited bundle updated alongside category rename, got diff=%+v", diff3)
	}
	if !slices.Equal(changes3.BundlesUpdated, []string{"com.example.standalone"}) || len(changes3.ProductsUpdated) != 0 {
		t.Fatalf("expected only edited bundle in EntityChanges, got %+v", changes3)
	}

	// 4. Deleting a category and adding a different unrelated category reports removed + added + affected bundle.
	deletedAndAdded := Index{
		Version:   FormatVersion,
		ReleaseId: "2026-12-11-001",
		Categories: []Category{
			{Id: "payments", Name: LocalizedText{"en": "Payments", "ru": "Платежи"}},
			{Id: "games", Name: LocalizedText{"en": "Games", "ru": "Игры"}},
		},
		Products: []Product{
			{
				Id:         prodId,
				Name:       "Alpha Bank",
				Icon:       iconName,
				Country:    "ru",
				Categories: []string{"payments"},
			},
		},
		Bundles: []Bundle{
			{
				Id:         "com.example.standalone",
				Name:       "Standalone App",
				Country:    "ru",
				Categories: []string{"payments"},
				Versions: []Version{
					{Version: "1.0", Build: "1", CdHash: "cd-1"},
				},
			},
		},
	}
	diff4 := ComputeDiff(&base, deletedAndAdded)
	if !slices.Equal(diff4.CategoriesRemoved, []string{"Finance"}) || !slices.Equal(diff4.CategoriesAdded, []string{"Games"}) {
		t.Fatalf("expected CategoriesRemoved=[Finance] and CategoriesAdded=[Games], got %+v", diff4)
	}
	if !slices.Equal(diff4.ProductsUpdated, []string{"Alpha Bank"}) || !slices.Equal(diff4.BundlesUpdated, []string{"com.example.standalone"}) {
		t.Fatalf("expected affected product and bundle updated when category was truly removed, got %+v", diff4)
	}
}

func makeTestIcon(t *testing.T, fill color.NRGBA) (string, []byte) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetNRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	name, out, err := NormalizeIcon(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(out)
	if name != hex.EncodeToString(sum[:])[:iconHashHexLen]+".png" {
		t.Fatalf("unexpected normalized icon name %q", name)
	}
	return name, out
}

func repeatHex(chunk string, totalLen int) string {
	return strings.Repeat(chunk, totalLen/len(chunk))
}

func TestPublishedAtRoundTripValidationAndStamp(t *testing.T) {
	idx := Index{
		Version:   FormatVersion,
		Store:     StoreMeta{Id: DefStoreId, Name: DefStoreName, FilesUrl: DefStoreFilesUrl},
		ReleaseId: "2026-12-12-001",
		Bundles: []Bundle{
			{
				Id:   "com.example.pub",
				Name: "Pub App",
				Versions: []Version{
					{
						Version:     "2.0",
						Build:       "20",
						ReleasedAt:  "2026-12-10T09:00:00Z",
						PublishedAt: "2026-12-12T15:30:00+03:00",
						CdHash:      repeatHex("aa", cdHashHexLen),
						File:        AssetFile{Path: "2026-12-12-001/v2.ipa", Size: 100, Sha256: repeatHex("11", sha256HexLen)},
					},
					{
						Version: "1.0",
						Build:   "10",
						CdHash:  repeatHex("bb", cdHashHexLen),
						File:    AssetFile{Path: "2026-12-12-001/v1.ipa", Size: 100, Sha256: repeatHex("22", sha256HexLen)},
					},
				},
			},
		},
	}

	raw, err := EncodeYaml(idx)
	if err != nil {
		t.Fatalf("EncodeYaml failed: %v", err)
	}
	if !strings.Contains(string(raw), `publishedAt: "2026-12-12T12:30:00Z"`) {
		t.Fatalf("expected UTC-normalized publishedAt in YAML:\n%s", string(raw))
	}

	decoded, err := DecodeYaml(raw)
	if err != nil {
		t.Fatalf("DecodeYaml failed: %v", err)
	}
	if got := decoded.Bundles[0].Versions[0].PublishedAt; got != "2026-12-12T12:30:00Z" {
		t.Fatalf("expected UTC PublishedAt on v2, got %q", got)
	}
	if got := decoded.Bundles[0].Versions[1].PublishedAt; got != "" {
		t.Fatalf("expected empty PublishedAt on v1, got %q", got)
	}

	if stamped := StampPublishedAt(&decoded, "2026-12-12T20:00:00Z"); stamped != 1 {
		t.Fatalf("expected StampPublishedAt to update 1 version, got %d", stamped)
	}
	if got := decoded.Bundles[0].Versions[0].PublishedAt; got != "2026-12-12T12:30:00Z" {
		t.Fatalf("expected existing PublishedAt preserved, got %q", got)
	}
	if got := decoded.Bundles[0].Versions[1].PublishedAt; got != "2026-12-12T20:00:00Z" {
		t.Fatalf("expected empty PublishedAt stamped, got %q", got)
	}

	invalid := decoded.Clone()
	invalid.Bundles[0].Versions[0].PublishedAt = "not-a-timestamp"
	if err := Validate(invalid); err == nil || !strings.Contains(err.Error(), "publishedAt") {
		t.Fatalf("expected invalid publishedAt validation error, got %v", err)
	}
}
