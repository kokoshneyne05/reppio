package storeindex

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type legacyV1Tag struct {
	Id      string   `yaml:"id"`
	Name    string   `yaml:"name"`
	Aliases []string `yaml:"aliases,omitempty"`
	Color   TagColor `yaml:"color,omitempty"`
	Weight  int      `yaml:"weight,omitempty"`
}

type legacyV1Index struct {
	Version   uint64        `yaml:"version"`
	Store     StoreMeta     `yaml:"store"`
	ReleaseId string        `yaml:"releaseId"`
	Icons     *AssetFile    `yaml:"icons,omitempty"`
	Tags      []legacyV1Tag `yaml:"tags,omitempty"`
	Apps      []legacyV1App `yaml:"apps"`
}

type legacyV1App struct {
	BundleId   string            `yaml:"bundleId"`
	AppId      uint64            `yaml:"appId,omitempty"`
	Name       string            `yaml:"name"`
	ArtistName string            `yaml:"artistName,omitempty"`
	ArtistId   uint64            `yaml:"artistId,omitempty"`
	Icon       string            `yaml:"icon,omitempty"`
	Tags       []string          `yaml:"tags,omitempty"`
	Aliases    []string  `yaml:"aliases,omitempty"`
	Versions   []Version `yaml:"versions"`
}

func formatUuidV4(b [16]byte) string {
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// NewUuidV4 generates a random lowercase RFC 4122 UUIDv4 string.
func NewUuidV4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return formatUuidV4(b)
}

// ValidUuidV4 reports whether id is a valid lowercase canonical UUIDv4 string.
func ValidUuidV4(id string) bool {
	if len(id) != uuidV4Len {
		return false
	}
	if id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		return false
	}
	if id[14] != '4' {
		return false
	}
	switch id[19] {
	case '8', '9', 'a', 'b':
	default:
		return false
	}
	for i := range len(id) {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// NewTagId generates a random lowercase RFC 4122 UUIDv4 identifier for a store tag.
func NewTagId() string {
	return NewUuidV4()
}

// ValidTagId reports whether id is a valid lowercase canonical UUIDv4 tag identifier.
func ValidTagId(id string) bool {
	return ValidUuidV4(id)
}

// NewProductId generates a random lowercase RFC 4122 UUIDv4 identifier for a store product.
func NewProductId() string {
	return NewUuidV4()
}

// ValidProductId reports whether id is a valid lowercase canonical UUIDv4 product identifier.
func ValidProductId(id string) bool {
	return ValidUuidV4(id)
}

// ValidCategoryId reports whether id is a lowercase ASCII slug matching [a-z0-9] ([a-z0-9-]*[a-z0-9])?.
func ValidCategoryId(id string) bool {
	if id == "" || len(id) > maxCategoryIdLen {
		return false
	}
	for i := range len(id) {
		c := id[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if isAlnum {
			continue
		}
		if c == '-' && i > 0 && i < len(id)-1 {
			continue
		}
		return false
	}
	return true
}

// NormalizeCountryCode returns a trimmed lowercase country code.
func NormalizeCountryCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

// ValidCountryCode reports whether code is a valid lowercase ISO 3166-1 alpha-2 country code.
func ValidCountryCode(code string) bool {
	if len(code) != countryCodeLen {
		return false
	}
	return (code[0] >= 'a' && code[0] <= 'z') && (code[1] >= 'a' && code[1] <= 'z')
}

// DecodeYaml parses and validates a v2 store index YAML document.
// Unknown optional fields are ignored for forward compatibility, while versions > FormatVersion return ErrUnsupportedVersion
// and versions < FormatVersion return ErrLegacyFormatVersion even when older schemas have incompatible field types.
func DecodeYaml(raw []byte) (Index, error) {
	var hdr struct {
		Version *uint64 `yaml:"version"`
	}
	if err := yaml.Unmarshal(raw, &hdr); err == nil && hdr.Version != nil {
		if *hdr.Version > FormatVersion {
			return Index{}, fmt.Errorf("%w %d", ErrUnsupportedVersion, *hdr.Version)
		}
		if *hdr.Version < FormatVersion {
			return Index{}, fmt.Errorf("%w %d", ErrLegacyFormatVersion, *hdr.Version)
		}
	}
	var idx Index
	if err := yaml.Unmarshal(raw, &idx); err != nil {
		return Index{}, fmt.Errorf("storeindex: decode yaml: %w", err)
	}
	if idx.Version > FormatVersion {
		return Index{}, fmt.Errorf("%w %d", ErrUnsupportedVersion, idx.Version)
	}
	if idx.Version != FormatVersion {
		return Index{}, fmt.Errorf("%w %d", ErrLegacyFormatVersion, idx.Version)
	}
	if idx.Bundles == nil {
		idx.Bundles = []Bundle{}
	}
	if err := Validate(idx); err != nil {
		return Index{}, err
	}
	return idx, nil
}

// Canonicalize deterministically sorts categories, tags, products, bundles, reference lists, and versions.
func Canonicalize(idx *Index) {
	if idx == nil {
		return
	}
	if idx.Bundles == nil {
		idx.Bundles = []Bundle{}
	}
	idx.IconsSha256 = strings.ToLower(strings.TrimSpace(idx.IconsSha256))

	for i := range idx.Categories {
		idx.Categories[i].Id = strings.ToLower(strings.TrimSpace(idx.Categories[i].Id))
		idx.Categories[i].Name = NormalizeLocalizedText(idx.Categories[i].Name)
		idx.Categories[i].Aliases = uniqueNonEmpty(idx.Categories[i].Aliases)
	}
	slices.SortFunc(idx.Categories, func(a, b Category) int {
		return strings.Compare(a.Id, b.Id)
	})

	for i := range idx.Tags {
		idx.Tags[i].Name = NormalizeLocalizedText(idx.Tags[i].Name)
		idx.Tags[i].Aliases = uniqueNonEmpty(idx.Tags[i].Aliases)
	}
	slices.SortFunc(idx.Tags, func(a, b Tag) int {
		if c := strings.Compare(a.Name.Primary(), b.Name.Primary()); c != 0 {
			return c
		}
		return strings.Compare(a.Id, b.Id)
	})
	tagById := make(map[string]Tag, len(idx.Tags))
	for _, tag := range idx.Tags {
		tagById[tag.Id] = tag
	}

	for i := range idx.Products {
		idx.Products[i].Name = strings.TrimSpace(idx.Products[i].Name)
		idx.Products[i].Country = NormalizeCountryCode(idx.Products[i].Country)
		idx.Products[i].Aliases = uniqueNonEmpty(idx.Products[i].Aliases)
		idx.Products[i].Categories = sortCategoryRefs(idx.Products[i].Categories)
		idx.Products[i].Tags = sortTagRefs(idx.Products[i].Tags, tagById)
	}
	slices.SortFunc(idx.Products, func(a, b Product) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Id, b.Id)
	})

	slices.SortFunc(idx.Bundles, func(a, b Bundle) int {
		return strings.Compare(a.Id, b.Id)
	})
	for i := range idx.Bundles {
		idx.Bundles[i].ProductId = strings.TrimSpace(idx.Bundles[i].ProductId)
		idx.Bundles[i].Country = NormalizeCountryCode(idx.Bundles[i].Country)
		idx.Bundles[i].Aliases = uniqueNonEmpty(idx.Bundles[i].Aliases)
		idx.Bundles[i].Description = NormalizeLocalizedMultilineText(idx.Bundles[i].Description)
		idx.Bundles[i].Categories = sortCategoryRefs(idx.Bundles[i].Categories)
		idx.Bundles[i].Tags = sortTagRefs(idx.Bundles[i].Tags, tagById)
		for j := range idx.Bundles[i].Versions {
			normalizeRfc3339(&idx.Bundles[i].Versions[j].ReleasedAt)
			normalizeRfc3339(&idx.Bundles[i].Versions[j].PublishedAt)
		}
		slices.SortFunc(idx.Bundles[i].Versions, CompareVersionsNewestFirst)
	}
}

func normalizeRfc3339(ts *string) {
	if *ts == "" {
		return
	}
	if parsed, err := time.Parse(time.RFC3339, *ts); err == nil {
		*ts = parsed.UTC().Format(time.RFC3339)
	}
}

func validateOptionalRfc3339(field, ts, bundleId string) error {
	if ts == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, ts); err != nil {
		return fmt.Errorf("storeindex: invalid %s %q for %s", field, ts, bundleId)
	}
	return nil
}

func sortCategoryRefs(ids []string) []string {
	cleaned := uniqueNonEmpty(ids)
	slices.Sort(cleaned)
	return cleaned
}

// CompareTagOrder orders two public tags by weight descending, primary localized name fold-compared ascending, then id ascending.
func CompareTagOrder(weightA int, nameA, idA string, weightB int, nameB, idB string) int {
	if weightA != weightB {
		if weightB > weightA {
			return 1
		}
		return -1
	}
	if c := compareStringsFold(nameA, nameB); c != 0 {
		return c
	}
	return strings.Compare(idA, idB)
}

func sortTagRefs(ids []string, tagById map[string]Tag) []string {
	cleaned := uniqueNonEmpty(ids)
	slices.SortFunc(cleaned, func(a, b string) int {
		ta, tb := tagById[a], tagById[b]
		return CompareTagOrder(ta.Weight, ta.Name.Primary(), a, tb.Weight, tb.Name.Primary(), b)
	})
	return cleaned
}

// Validate verifies all invariants of a v2 store index.
func Validate(idx Index) error {
	if idx.Version > FormatVersion {
		return fmt.Errorf("%w %d", ErrUnsupportedVersion, idx.Version)
	}
	if idx.Version != FormatVersion {
		return fmt.Errorf("storeindex: unsupported format version %d", idx.Version)
	}
	if strings.TrimSpace(idx.Store.Id) == "" || strings.TrimSpace(idx.Store.Name) == "" || !validHttpUrl(idx.Store.FilesUrl) {
		return errors.New("storeindex: store.id, store.name, and valid http(s) store.filesUrl are required")
	}
	if idx.Store.Homepage != "" && !validHttpUrl(idx.Store.Homepage) {
		return fmt.Errorf("storeindex: invalid store.homepage %q", idx.Store.Homepage)
	}
	if !validReleaseId(idx.ReleaseId) {
		return fmt.Errorf("storeindex: invalid releaseId %q", idx.ReleaseId)
	}
	if idx.IconsSha256 != "" && !isLowerHex(idx.IconsSha256, sha256HexLen) {
		return fmt.Errorf("storeindex: invalid iconsSha256 %q", idx.IconsSha256)
	}

	catSet, err := validateCategories(idx.Categories)
	if err != nil {
		return err
	}
	tagSet, err := validateTags(idx.Tags)
	if err != nil {
		return err
	}
	prodSet, err := validateProducts(idx.Products, catSet, tagSet)
	if err != nil {
		return err
	}
	return validateBundles(idx.Bundles, prodSet, catSet, tagSet)
}

func validateCategories(categories []Category) (map[string]bool, error) {
	catSet := make(map[string]bool, len(categories))
	nameSet := make(map[string]bool, len(categories))
	prevId := ""
	for _, cat := range categories {
		if !ValidCategoryId(cat.Id) {
			return nil, fmt.Errorf("storeindex: invalid category id %q", cat.Id)
		}
		if catSet[cat.Id] {
			return nil, fmt.Errorf("storeindex: duplicate category id %q", cat.Id)
		}
		if prevId != "" && cat.Id <= prevId {
			return nil, fmt.Errorf("storeindex: categories must be strictly sorted by id (got %q after %q)", cat.Id, prevId)
		}
		prevId = cat.Id
		catSet[cat.Id] = true

		if err := ValidateLocalizedText(cat.Name, "category "+cat.Id); err != nil {
			return nil, err
		}
		primary := cat.Name.Primary()
		if nameSet[primary] {
			return nil, fmt.Errorf("storeindex: duplicate category name %q", primary)
		}
		nameSet[primary] = true
		if err := validateAliasList(cat.Aliases, "category "+cat.Id); err != nil {
			return nil, err
		}
	}
	return catSet, nil
}

func validateTags(tags []Tag) (map[string]bool, error) {
	tagSet := make(map[string]bool, len(tags))
	prevTag := ""
	for _, tag := range tags {
		primary := tag.Name.Primary()
		if !ValidUuidV4(tag.Id) {
			return nil, fmt.Errorf("storeindex: invalid tag id %q for %q", tag.Id, primary)
		}
		if tagSet[tag.Id] {
			return nil, fmt.Errorf("storeindex: duplicate tag id %q", tag.Id)
		}
		tagSet[tag.Id] = true
		if err := ValidateLocalizedText(tag.Name, "tag "+tag.Id); err != nil {
			return nil, err
		}
		if prevTag != "" && primary <= prevTag {
			return nil, fmt.Errorf("storeindex: tags must be strictly sorted by unique name (got %q after %q)", primary, prevTag)
		}
		prevTag = primary
		if !validTagColorToken(tag.Color) {
			return nil, fmt.Errorf("storeindex: invalid tag color %q for %q", tag.Color, primary)
		}
		if err := validateAliasList(tag.Aliases, "tag "+primary); err != nil {
			return nil, err
		}
	}
	return tagSet, nil
}

func validateProducts(products []Product, catSet, tagSet map[string]bool) (map[string]bool, error) {
	prodSet := make(map[string]bool, len(products))
	prevName := ""
	prevId := ""
	for _, p := range products {
		if !ValidUuidV4(p.Id) {
			return nil, fmt.Errorf("storeindex: invalid product id %q for %q", p.Id, p.Name)
		}
		if prodSet[p.Id] {
			return nil, fmt.Errorf("storeindex: duplicate product id %q", p.Id)
		}
		prodSet[p.Id] = true
		if strings.TrimSpace(p.Name) == "" {
			return nil, fmt.Errorf("storeindex: product %q name is required", p.Id)
		}
		if prevId != "" && (p.Name < prevName || (p.Name == prevName && p.Id <= prevId)) {
			return nil, fmt.Errorf("storeindex: products must be strictly sorted by (name, id) (got %q after %q)", p.Name, prevName)
		}
		prevName = p.Name
		prevId = p.Id

		if p.Icon != "" && !ValidIconName(p.Icon) {
			return nil, fmt.Errorf("storeindex: invalid icon filename %q for product %s", p.Icon, p.Id)
		}
		if p.Country != "" && !ValidCountryCode(p.Country) {
			return nil, fmt.Errorf("storeindex: invalid country code %q for product %s", p.Country, p.Id)
		}
		if err := validateAliasList(p.Aliases, "product "+p.Id); err != nil {
			return nil, err
		}
		if err := validateRefLists("product "+p.Id, p.Categories, p.Tags, catSet, tagSet); err != nil {
			return nil, err
		}
	}
	return prodSet, nil
}

func validateBundles(bundles []Bundle, prodSet, catSet, tagSet map[string]bool) error {
	seenCdHashes := make(map[string]bool)
	seenPaths := make(map[string]bool)
	prevBid := ""
	for _, b := range bundles {
		if b.Id == "" || strings.TrimSpace(b.Name) == "" {
			return errors.New("storeindex: bundle id and name are required")
		}
		if prevBid != "" && b.Id <= prevBid {
			return fmt.Errorf("storeindex: bundles must be strictly sorted by unique id (got %q after %q)", b.Id, prevBid)
		}
		prevBid = b.Id

		if b.ProductId != "" && !prodSet[b.ProductId] {
			return fmt.Errorf("storeindex: bundle %s references unknown productId %q", b.Id, b.ProductId)
		}
		if b.Icon != "" && !ValidIconName(b.Icon) {
			return fmt.Errorf("storeindex: invalid icon filename %q for %s", b.Icon, b.Id)
		}
		if b.Country != "" && !ValidCountryCode(b.Country) {
			return fmt.Errorf("storeindex: invalid country code %q for %s", b.Country, b.Id)
		}
		if err := validateAliasList(b.Aliases, "bundle "+b.Id); err != nil {
			return err
		}
		if err := ValidateOptionalLocalizedMultilineText(b.Description, "bundle "+b.Id+" description"); err != nil {
			return err
		}
		if err := validateRefLists("bundle "+b.Id, b.Categories, b.Tags, catSet, tagSet); err != nil {
			return err
		}
		if len(b.Versions) == 0 {
			return fmt.Errorf("storeindex: bundle %s has no versions", b.Id)
		}
		for _, ver := range b.Versions {
			if ver.Version == "" || ver.Build == "" {
				return fmt.Errorf("storeindex: version and build are required for %s", b.Id)
			}
			if err := validateOptionalRfc3339("releasedAt", ver.ReleasedAt, b.Id); err != nil {
				return err
			}
			if err := validateOptionalRfc3339("publishedAt", ver.PublishedAt, b.Id); err != nil {
				return err
			}
			if !isLowerHex(ver.CdHash, cdHashHexLen) {
				return fmt.Errorf("storeindex: invalid cdHash %q for %s", ver.CdHash, b.Id)
			}
			if seenCdHashes[ver.CdHash] {
				return fmt.Errorf("storeindex: duplicate cdHash %s", ver.CdHash)
			}
			seenCdHashes[ver.CdHash] = true

			if err := validateAssetFile(ver.File); err != nil {
				return fmt.Errorf("storeindex: %s %s (%s): %w", b.Id, ver.Version, ver.Build, err)
			}
			if seenPaths[ver.File.Path] {
				return fmt.Errorf("storeindex: duplicate file path %q", ver.File.Path)
			}
			seenPaths[ver.File.Path] = true
		}
	}
	return nil
}

func validateRefLists(owner string, catIds, tagIds []string, catSet, tagSet map[string]bool) error {
	seenCats := make(map[string]bool, len(catIds))
	for _, cid := range catIds {
		if !catSet[cid] {
			return fmt.Errorf("storeindex: %s references unknown category id %q", owner, cid)
		}
		if seenCats[cid] {
			return fmt.Errorf("storeindex: %s lists category id %q twice", owner, cid)
		}
		seenCats[cid] = true
	}
	seenTags := make(map[string]bool, len(tagIds))
	for _, tid := range tagIds {
		if !tagSet[tid] {
			return fmt.Errorf("storeindex: %s references unknown tag id %q", owner, tid)
		}
		if seenTags[tid] {
			return fmt.Errorf("storeindex: %s lists tag id %q twice", owner, tid)
		}
		seenTags[tid] = true
	}
	return nil
}

// EncodeYaml canonicalizes, validates, and serializes idx into deterministic v2 UTF-8 YAML.
func EncodeYaml(idx Index) ([]byte, error) {
	Canonicalize(&idx)
	if err := Validate(idx); err != nil {
		return nil, err
	}

	root := yamlMapping()
	appendYamlUint(root, "version", idx.Version)
	appendYamlNode(root, "store", encodeStoreNode(idx.Store))
	appendYamlString(root, "releaseId", idx.ReleaseId)
	appendOptString(root, "iconsSha256", idx.IconsSha256)
	appendYamlSeq(root, "categories", idx.Categories, encodeCategoryNode, false)
	appendYamlSeq(root, "tags", idx.Tags, encodeTagNode, false)
	appendYamlSeq(root, "products", idx.Products, encodeProductNode, false)
	appendYamlSeq(root, "bundles", idx.Bundles, encodeBundleNode, true)

	return marshalYamlDocument(root)
}

// BuildIndexZip serializes idx into index.v2.yaml and packs it into a deterministic index.v2.zip archive.
func BuildIndexZip(idx Index) (zipBytes []byte, yamlBytes []byte, err error) {
	yamlBytes, err = EncodeYaml(idx)
	if err != nil {
		return nil, nil, err
	}
	zipBytes, err = packSingleEntryZip(IndexFilename, yamlBytes)
	if err != nil {
		return nil, nil, err
	}
	return zipBytes, yamlBytes, nil
}

// ProjectV1 projects a v2 Index into the legacy v1 schema consumed by v1.1.0 clients.
// Only products (mapped to legacy tags without color and with weight 0) and bundles (mapped to apps) are included.
func ProjectV1(idx Index, iconsSize uint64) legacyV1Index {
	Canonicalize(&idx)
	return projectV1(idx, iconsSize)
}

func projectV1(idx Index, iconsSize uint64) legacyV1Index {

	var iconsAsset *AssetFile
	if idx.IconsSha256 != "" && iconsSize > 0 {
		iconsAsset = &AssetFile{
			Path:   idx.ReleaseId + "/" + IconsArchiveFilename,
			Size:   iconsSize,
			Sha256: idx.IconsSha256,
		}
	}

	usedNames := make(map[string]bool, len(idx.Products))
	tags := make([]legacyV1Tag, 0, len(idx.Products))
	for _, p := range idx.Products {
		name := p.Name
		if usedNames[name] {
			name = fmt.Sprintf("%s (%s)", p.Name, p.Id[:8])
		}
		usedNames[name] = true
		tags = append(tags, legacyV1Tag{
			Id:      p.Id,
			Name:    name,
			Aliases: slices.Clone(p.Aliases),
		})
	}
	slices.SortFunc(tags, func(a, b legacyV1Tag) int {
		return strings.Compare(a.Name, b.Name)
	})

	apps := make([]legacyV1App, len(idx.Bundles))
	for i, b := range idx.Bundles {
		var tagIds []string
		if b.ProductId != "" {
			tagIds = []string{b.ProductId}
		}
		apps[i] = legacyV1App{
			BundleId:   b.Id,
			AppId:      b.AppStoreId,
			Name:       b.Name,
			ArtistName: b.DeveloperName,
			ArtistId:   b.DeveloperId,
			Icon:       b.Icon,
			Tags:       tagIds,
			Aliases:    slices.Clone(b.Aliases),
			Versions:   slices.Clone(b.Versions),
		}
	}

	return legacyV1Index{
		Version:   LegacyFormatVersion,
		Store:     idx.Store,
		ReleaseId: idx.ReleaseId,
		Icons:     iconsAsset,
		Tags:      tags,
		Apps:      apps,
	}
}

// BuildLegacyIndexZip generates a deterministic legacy v1 index.yaml + index.zip projection alongside v2 releases.
func BuildLegacyIndexZip(idx Index, iconsSize uint64) (zipBytes []byte, yamlBytes []byte, err error) {
	Canonicalize(&idx)
	if err := Validate(idx); err != nil {
		return nil, nil, err
	}
	v1 := projectV1(idx, iconsSize)

	root := yamlMapping()
	appendYamlUint(root, "version", v1.Version)
	appendYamlNode(root, "store", encodeStoreNode(v1.Store))
	appendYamlString(root, "releaseId", v1.ReleaseId)
	if v1.Icons != nil {
		appendYamlNode(root, "icons", encodeAssetNode(*v1.Icons))
	}
	appendYamlSeq(root, "tags", v1.Tags, encodeLegacyTagNode, false)
	appendYamlSeq(root, "apps", v1.Apps, encodeLegacyAppNode, true)

	yamlBytes, err = marshalYamlDocument(root)
	if err != nil {
		return nil, nil, err
	}
	zipBytes, err = packSingleEntryZip(LegacyIndexFilename, yamlBytes)
	if err != nil {
		return nil, nil, err
	}
	return zipBytes, yamlBytes, nil
}

// ReadIndexZip extracts and validates index.v2.yaml from a zip archive.
func ReadIndexZip(zipBytes []byte) (Index, error) {
	idx, _, err := ReadIndexZipRaw(zipBytes)
	return idx, err
}

// ReadIndexZipRaw extracts, validates, and returns the decoded Index and exact raw index.v2.yaml bytes.
func ReadIndexZipRaw(zipBytes []byte) (idx Index, rawYaml []byte, err error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return Index{}, nil, fmt.Errorf("storeindex: open index archive: %w", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != IndexFilename {
		return Index{}, nil, fmt.Errorf("storeindex: index archive must contain only %s", IndexFilename)
	}
	f := zr.File[0]
	if f.UncompressedSize64 > maxIndexYamlBytes {
		return Index{}, nil, fmt.Errorf("storeindex: %s exceeds maximum allowed size", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return Index{}, nil, err
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxIndexYamlBytes+1))
	if err != nil {
		return Index{}, nil, err
	}
	if len(raw) > maxIndexYamlBytes {
		return Index{}, nil, fmt.Errorf("storeindex: %s exceeds maximum allowed size", f.Name)
	}
	parsed, err := DecodeYaml(raw)
	if err != nil {
		return Index{}, nil, err
	}
	return parsed, raw, nil
}

func marshalYamlDocument(root *yaml.Node) ([]byte, error) {
	doc := &yaml.Node{
		Kind:    yaml.DocumentNode,
		Content: []*yaml.Node{root},
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func packSingleEntryZip(filename string, data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})
	hdr := &zip.FileHeader{
		Name:     filename,
		Method:   zip.Deflate,
		Modified: deterministicZipTime(),
	}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func deterministicZipTime() time.Time {
	return time.Date(deterministicYear, time.January, 1, 0, 0, 0, 0, time.UTC)
}

func appendOptString(n *yaml.Node, key, value string) {
	if value != "" {
		appendYamlString(n, key, value)
	}
}

func appendOptUint(n *yaml.Node, key string, value uint64) {
	if value > 0 {
		appendYamlUint(n, key, value)
	}
}

func appendYamlSeq[T any](n *yaml.Node, key string, items []T, encode func(T) *yaml.Node, includeEmpty bool) {
	if len(items) == 0 && !includeEmpty {
		return
	}
	seq := yamlSequence(len(items) == 0)
	for _, item := range items {
		seq.Content = append(seq.Content, encode(item))
	}
	appendYamlNode(n, key, seq)
}

func encodeStoreNode(s StoreMeta) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "id", s.Id)
	appendYamlString(n, "name", s.Name)
	appendOptString(n, "description", s.Description)
	appendOptString(n, "homepage", s.Homepage)
	appendYamlString(n, "filesUrl", s.FilesUrl)
	return n
}

func encodeAssetNode(a AssetFile) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "path", a.Path)
	appendYamlUint(n, "size", a.Size)
	appendYamlString(n, "sha256", a.Sha256)
	return n
}

func encodeStringFlowList(mapping *yaml.Node, key string, items []string) {
	if len(items) == 0 {
		return
	}
	seq := yamlSequence(true)
	for _, item := range items {
		seq.Content = append(seq.Content, quotedScalar(item))
	}
	appendYamlNode(mapping, key, seq)
}

func encodeLocalizedTextNode(m LocalizedText) *yaml.Node {
	n := yamlMapping()
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		appendYamlString(n, k, m[k])
	}
	return n
}

func encodeCategoryNode(cat Category) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "id", cat.Id)
	appendYamlNode(n, "name", encodeLocalizedTextNode(cat.Name))
	encodeStringFlowList(n, "aliases", cat.Aliases)
	return n
}

func encodeTagNode(tag Tag) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "id", tag.Id)
	appendYamlNode(n, "name", encodeLocalizedTextNode(tag.Name))
	encodeStringFlowList(n, "aliases", tag.Aliases)
	if tag.Color != "" {
		appendYamlString(n, "color", string(tag.Color))
	}
	if tag.Weight != 0 {
		appendYamlInt(n, "weight", tag.Weight)
	}
	return n
}

func encodeLegacyTagNode(tag legacyV1Tag) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "id", tag.Id)
	appendYamlString(n, "name", tag.Name)
	encodeStringFlowList(n, "aliases", tag.Aliases)
	return n
}

func encodeProductNode(prod Product) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "id", prod.Id)
	appendYamlString(n, "name", prod.Name)
	encodeStringFlowList(n, "aliases", prod.Aliases)
	appendOptString(n, "icon", prod.Icon)
	appendOptString(n, "country", prod.Country)
	encodeStringFlowList(n, "categories", prod.Categories)
	encodeStringFlowList(n, "tags", prod.Tags)
	return n
}

func encodeBundleNode(b Bundle) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "id", b.Id)
	appendOptString(n, "productId", b.ProductId)
	appendOptUint(n, "appStoreId", b.AppStoreId)
	appendYamlString(n, "name", b.Name)
	encodeStringFlowList(n, "aliases", b.Aliases)
	if len(b.Description) > 0 {
		appendYamlNode(n, "description", encodeLocalizedTextNode(b.Description))
	}
	appendOptString(n, "developerName", b.DeveloperName)
	appendOptUint(n, "developerId", b.DeveloperId)
	appendOptString(n, "icon", b.Icon)
	appendOptString(n, "country", b.Country)
	encodeStringFlowList(n, "categories", b.Categories)
	encodeStringFlowList(n, "tags", b.Tags)
	appendYamlSeq(n, "versions", b.Versions, encodeVersionNode, true)
	return n
}

func encodeLegacyAppNode(app legacyV1App) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "bundleId", app.BundleId)
	appendOptUint(n, "appId", app.AppId)
	appendYamlString(n, "name", app.Name)
	appendOptString(n, "artistName", app.ArtistName)
	appendOptUint(n, "artistId", app.ArtistId)
	appendOptString(n, "icon", app.Icon)
	encodeStringFlowList(n, "tags", app.Tags)
	encodeStringFlowList(n, "aliases", app.Aliases)
	appendYamlSeq(n, "versions", app.Versions, encodeVersionNode, true)
	return n
}

func encodeVersionNode(v Version) *yaml.Node {
	n := yamlMapping()
	appendYamlString(n, "version", v.Version)
	appendYamlString(n, "build", v.Build)
	appendOptString(n, "minOs", v.MinOs)
	appendOptString(n, "releasedAt", v.ReleasedAt)
	appendOptString(n, "publishedAt", v.PublishedAt)
	appendYamlString(n, "cdHash", v.CdHash)
	appendYamlNode(n, "file", encodeAssetNode(v.File))
	return n
}

func yamlMapping() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func yamlSequence(flow bool) *yaml.Node {
	style := yaml.Style(0)
	if flow {
		style = yaml.FlowStyle
	}
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: style}
}

func quotedScalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: value}
}

func appendYamlNode(mapping *yaml.Node, key string, val *yaml.Node) {
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, val)
}

func appendYamlString(mapping *yaml.Node, key, value string) {
	appendYamlNode(mapping, key, quotedScalar(value))
}

func appendYamlUint(mapping *yaml.Node, key string, value uint64) {
	appendYamlNode(mapping, key, &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!int",
		Value: strconv.FormatUint(value, 10),
	})
}

func appendYamlInt(mapping *yaml.Node, key string, value int) {
	appendYamlNode(mapping, key, &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!int",
		Value: strconv.Itoa(value),
	})
}

// CompareVersionsNewestFirst orders versions by RFC3339 ReleasedAt descending (present before empty),
// breaking ties by natural Version descending, natural Build descending, CdHash, and File.Sha256.
func CompareVersionsNewestFirst(a, b Version) int {
	ta, okA := parseReleasedAtTime(a.ReleasedAt)
	tb, okB := parseReleasedAtTime(b.ReleasedAt)
	if okA != okB {
		if okA {
			return -1
		}
		return 1
	}
	if okA && !ta.Equal(tb) {
		return tb.Compare(ta)
	}
	if c := compareNatural(b.Version, a.Version); c != 0 {
		return c
	}
	if c := compareNatural(b.Build, a.Build); c != 0 {
		return c
	}
	if c := strings.Compare(a.CdHash, b.CdHash); c != 0 {
		return c
	}
	return strings.Compare(a.File.Sha256, b.File.Sha256)
}

func parseReleasedAtTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func compareNatural(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := isAsciiDigit(a[ia])
		db := isAsciiDigit(b[ib])
		if da && db {
			ea, eb := ia, ib
			for ea < len(a) && isAsciiDigit(a[ea]) {
				ea++
			}
			for eb < len(b) && isAsciiDigit(b[eb]) {
				eb++
			}
			sa := strings.TrimLeft(a[ia:ea], "0")
			sb := strings.TrimLeft(b[ib:eb], "0")
			if len(sa) != len(sb) {
				if len(sa) < len(sb) {
					return -1
				}
				return 1
			}
			if c := strings.Compare(sa, sb); c != 0 {
				return c
			}
			if ea-ia != eb-ib {
				if ea-ia < eb-ib {
					return -1
				}
				return 1
			}
			ia, ib = ea, eb
			continue
		}
		if da != db {
			if !da {
				return -1
			}
			return 1
		}
		if a[ia] != b[ib] {
			if a[ia] < b[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	switch {
	case ia < len(a):
		return 1
	case ib < len(b):
		return -1
	default:
		return 0
	}
}

func isAsciiDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func validHttpUrl(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil && u.Fragment == ""
}

func hasUnsafePathByte(s string, extra string) bool {
	if strings.ContainsAny(s, extra) {
		return true
	}
	for i := range len(s) {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func validReleaseId(id string) bool {
	if id == "" || id == "." || id == ".." || hasUnsafePathByte(id, "/\\ ?#% \t\r\n") {
		return false
	}
	return true
}

func validateAssetFile(file AssetFile) error {
	if !validAssetPath(file.Path) {
		return fmt.Errorf("invalid asset path %q", file.Path)
	}
	if file.Size == 0 || file.Size > math.MaxInt64 {
		return fmt.Errorf("asset %q size out of range", file.Path)
	}
	if !isLowerHex(file.Sha256, sha256HexLen) {
		return fmt.Errorf("invalid sha256 %q for %q", file.Sha256, file.Path)
	}
	return nil
}

func validAssetPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") {
		return false
	}
	parts := strings.Split(p, "/")
	if len(parts) != 2 {
		return false
	}
	releaseId, fileName := parts[0], parts[1]
	if !validReleaseId(releaseId) || fileName == "" || fileName == "." || fileName == ".." {
		return false
	}
	return !hasUnsafePathByte(fileName, "\\ ?#% \t\r\n")
}

func isLowerHex(s string, wantLen int) bool {
	if len(s) != wantLen {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validTagColorToken(color TagColor) bool {
	if color == "" {
		return true
	}
	if len(color) > maxTagColorLen {
		return false
	}
	for i := range len(color) {
		c := color[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func validateAliasList(aliases []string, owner string) error {
	for _, alias := range aliases {
		if strings.TrimSpace(alias) == "" {
			return fmt.Errorf("storeindex: %s has empty alias", owner)
		}
	}
	return nil
}
