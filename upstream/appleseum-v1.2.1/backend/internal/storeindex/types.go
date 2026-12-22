// Package storeindex implements the appleseum-store v2 index, legacy v1 projection, icon archive, and release metadata codecs.
package storeindex

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	FormatVersion              = uint64(2)
	LegacyFormatVersion        = uint64(1)
	IndexFilename              = "index.v2.yaml"
	IndexArchiveFilename       = "index.v2.zip"
	LegacyIndexFilename        = "index.yaml"
	LegacyIndexArchiveFilename = "index.zip"
	IconsArchiveFilename       = "icons.zip"
	ChecksumsFilename          = "SHA256SUMS"

	DefStoreId          = "hyperion-cs/appleseum-store"
	DefStoreName        = "Appleseum Store"
	DefStoreDescription = "Curated Apple-signed iOS/iPadOS apps in Appleseum format"
	DefStoreHomepage    = "https://github.com/hyperion-cs/appleseum-store"
	DefStoreFilesUrl    = "https://github.com/hyperion-cs/appleseum-store/releases/download"

	DuplicateCdHash  DuplicateKind = "cd_hash"
	DuplicateVersion DuplicateKind = "version"

	TagColorBlue   TagColor = "blue"
	TagColorPurple TagColor = "purple"
	TagColorGreen  TagColor = "green"
	TagColorAmber  TagColor = "amber"
	TagColorRed    TagColor = "red"
	TagColorGray   TagColor = "gray"
)

const (
	iconHashHexLen     = 16
	uuidV4Len          = 36
	maxCategoryIdLen   = 64
	countryCodeLen     = 2
	maxTagColorLen     = 32
	cdHashHexLen       = 40
	sha256HexLen       = 64
	assetHashPrefixLen = 8
	maxIndexYamlBytes  = 33_554_432
	maxIconFileBytes   = 2_097_152
	maxIconsEntries    = 50_000
	maxIconsTotalBytes = 134_217_728
	deterministicYear  = 1_980
)

// Sentinel errors returned by storeindex validation and lookup helpers.
var (
	ErrUnsupportedVersion  = errors.New("storeindex: unsupported format version")
	ErrLegacyFormatVersion = errors.New("storeindex: legacy format version")
	ErrNotFound            = errors.New("storeindex: entity not found")
	ErrInvalidProduct             = errors.New("storeindex: invalid product reference")
	ErrInvalidCategory            = errors.New("storeindex: invalid category reference")
	ErrInvalidTag                 = errors.New("storeindex: invalid tag reference")
	ErrInvalidCountry             = errors.New("storeindex: invalid country code")
	ErrBundleAssignedToProduct    = errors.New("storeindex: bundle already assigned to a product")
	ErrCategoryRequiredByProducts = errors.New("storeindex: category is the only category for one or more products")
)

// ProductValidationError reports which required product fields are missing.
type ProductValidationError struct {
	MissingFields []string
}

func (e *ProductValidationError) Error() string {
	return fmt.Sprintf("storeindex: missing required product fields: %s", strings.Join(e.MissingFields, ", "))
}

func (e *ProductValidationError) Unwrap() error { return ErrInvalidProduct }

// CategoryRequiredError reports products that cannot lose their only category.
type CategoryRequiredError struct {
	ProductIds []string
}

func (e *CategoryRequiredError) Error() string {
	return fmt.Sprintf("storeindex: category required by products: %s", strings.Join(e.ProductIds, ", "))
}

func (e *CategoryRequiredError) Unwrap() error { return ErrCategoryRequiredByProducts }

// BundleAssignedError reports bundles already linked to another product.
type BundleAssignedError struct {
	BundleIds []string
}

func (e *BundleAssignedError) Error() string {
	return fmt.Sprintf("storeindex: bundles already assigned to a product: %s", strings.Join(e.BundleIds, ", "))
}

func (e *BundleAssignedError) Unwrap() error { return ErrBundleAssignedToProduct }

// DuplicateKind classifies why a candidate IPA collides with an existing store version.
type DuplicateKind string

// TagColor names a theme-aware visual badge color token for public store tags.
type TagColor string

// TagColors enumerates all supported public tag colors in palette order.
var TagColors = []TagColor{
	TagColorBlue,
	TagColorPurple,
	TagColorGreen,
	TagColorAmber,
	TagColorRed,
	TagColorGray,
}

// ValidTagColor reports whether color is empty or one of the supported TagColors.
func ValidTagColor(color TagColor) bool {
	if color == "" {
		return true
	}
	return slices.Contains(TagColors, color)
}

// NormalizeTagColor returns a supported TagColor, defaulting empty or unknown values to TagColorBlue.
func NormalizeTagColor(color TagColor) TagColor {
	if slices.Contains(TagColors, color) {
		return color
	}
	return TagColorBlue
}

// Index is the root structure of index.v2.yaml (format version 2).
type Index struct {
	Version     uint64     `yaml:"version" json:"version"`
	Store       StoreMeta  `yaml:"store" json:"store"`
	ReleaseId   string     `yaml:"releaseId" json:"releaseId"`
	IconsSha256 string     `yaml:"iconsSha256,omitempty" json:"iconsSha256,omitempty"`
	Categories  []Category `yaml:"categories,omitempty" json:"categories,omitempty"`
	Tags        []Tag      `yaml:"tags,omitempty" json:"tags,omitempty"`
	Products    []Product  `yaml:"products,omitempty" json:"products,omitempty"`
	Bundles     []Bundle   `yaml:"bundles" json:"bundles"`
}

// StoreMeta describes the store identity and file download root.
type StoreMeta struct {
	Id          string `yaml:"id" json:"id"`
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Homepage    string `yaml:"homepage,omitempty" json:"homepage,omitempty"`
	FilesUrl    string `yaml:"filesUrl" json:"filesUrl"`
}

// AssetFile describes one downloadable release asset relative to store.filesUrl.
type AssetFile struct {
	Path   string `yaml:"path" json:"path"`
	Size   uint64 `yaml:"size" json:"size"`
	Sha256 string `yaml:"sha256" json:"sha256"`
}

// LocalizedText maps lowercase ISO 639-1 language codes (e.g. "en", "ru") to localized display strings.
type LocalizedText map[string]string

// Clone returns a shallow copy of m.
func (m LocalizedText) Clone() LocalizedText {
	if m == nil {
		return nil
	}
	return maps.Clone(m)
}

// Equal reports whether m and other contain identical language-to-text pairs.
func (m LocalizedText) Equal(other LocalizedText) bool {
	return maps.Equal(m, other)
}

// Primary returns the canonical representative string ("en" first, otherwise the lexicographically smallest non-empty language key).
func (m LocalizedText) Primary() string {
	if len(m) == 0 {
		return ""
	}
	if v := m["en"]; v != "" {
		return v
	}
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	if len(keys) == 0 {
		return ""
	}
	return m[keys[0]]
}

// Values returns all non-empty localized values sorted deterministically by language key.
func (m LocalizedText) Values() []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

// ValidLangCode reports whether code is a 2-letter lowercase ASCII ISO 639-1 language code.
func ValidLangCode(code string) bool {
	if len(code) != countryCodeLen {
		return false
	}
	return (code[0] >= 'a' && code[0] <= 'z') && (code[1] >= 'a' && code[1] <= 'z')
}

// NormalizeLocalizedText trims keys/values, lowercases language codes, and drops empty values.
func NormalizeLocalizedText(in LocalizedText) LocalizedText {
	if len(in) == 0 {
		return nil
	}
	out := make(LocalizedText, len(in))
	for k, v := range in {
		nk := strings.ToLower(strings.TrimSpace(k))
		nv := strings.TrimSpace(v)
		if nk == "" || nv == "" {
			continue
		}
		out[nk] = nv
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ValidateLocalizedText checks that m has at least one non-empty entry and only valid language keys.
func ValidateLocalizedText(m LocalizedText, owner string) error {
	if len(m) == 0 {
		return fmt.Errorf("storeindex: %s name is required", owner)
	}
	return ValidateOptionalLocalizedMultilineText(m, owner)
}

// NormalizeLocalizedMultilineText trims keys/values, normalizes line endings to LF, lowercases language codes, and drops empty values.
func NormalizeLocalizedMultilineText(in LocalizedText) LocalizedText {
	if len(in) == 0 {
		return nil
	}
	out := make(LocalizedText, len(in))
	for k, v := range in {
		nk := strings.ToLower(strings.TrimSpace(k))
		nv := strings.ReplaceAll(v, "\r\n", "\n")
		nv = strings.ReplaceAll(nv, "\r", "\n")
		nv = strings.TrimSpace(nv)
		if nk == "" || nv == "" {
			continue
		}
		out[nk] = nv
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ValidateOptionalLocalizedMultilineText checks that any present entries in m have valid language codes and trimmed non-empty text.
func ValidateOptionalLocalizedMultilineText(m LocalizedText, owner string) error {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !ValidLangCode(k) {
			return fmt.Errorf("storeindex: invalid language code %q for %s", k, owner)
		}
		v := m[k]
		if strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v {
			return fmt.Errorf("storeindex: %s[%q] must be non-empty without surrounding whitespace", owner, k)
		}
	}
	return nil
}

// Category describes a catalog category keyed by slug id with localized names and searchable aliases.
type Category struct {
	Id      string        `yaml:"id" json:"id"`
	Name    LocalizedText `yaml:"name" json:"name"`
	Aliases []string      `yaml:"aliases,omitempty" json:"aliases,omitempty"`
}

// Tag describes a visible badge tag with localized names, optional palette color, sort weight, and search aliases.
type Tag struct {
	Id      string        `yaml:"id" json:"id"`
	Name    LocalizedText `yaml:"name" json:"name"`
	Aliases []string      `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	Color   TagColor      `yaml:"color,omitempty" json:"color,omitempty"`
	Weight  int           `yaml:"weight,omitempty" json:"weight,omitempty"`
}

// Product groups one logical app (e.g. a bank) across its original and mimicry bundle identifiers.
type Product struct {
	Id         string   `yaml:"id" json:"id"`
	Name       string   `yaml:"name" json:"name"`
	Aliases    []string `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	Icon       string   `yaml:"icon,omitempty" json:"icon,omitempty"`
	Country    string   `yaml:"country,omitempty" json:"country,omitempty"`
	Categories []string `yaml:"categories,omitempty" json:"categories,omitempty"`
	Tags       []string `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// Bundle describes one bundle identifier, optional product link, metadata, and available versions.
type Bundle struct {
	Id            string        `yaml:"id" json:"id"`
	ProductId     string        `yaml:"productId,omitempty" json:"productId,omitempty"`
	AppStoreId    uint64        `yaml:"appStoreId,omitempty" json:"appStoreId,omitempty"`
	Name          string        `yaml:"name" json:"name"`
	Aliases       []string      `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	Description   LocalizedText `yaml:"description,omitempty" json:"description,omitempty"`
	DeveloperName string        `yaml:"developerName,omitempty" json:"developerName,omitempty"`
	DeveloperId   uint64        `yaml:"developerId,omitempty" json:"developerId,omitempty"`
	Icon          string        `yaml:"icon,omitempty" json:"icon,omitempty"`
	Country       string        `yaml:"country,omitempty" json:"country,omitempty"`
	Categories    []string      `yaml:"categories,omitempty" json:"categories,omitempty"`
	Tags          []string      `yaml:"tags,omitempty" json:"tags,omitempty"`
	Versions      []Version     `yaml:"versions" json:"versions"`
}

// Version describes one Apple-signed IPA build of a Bundle.
type Version struct {
	Version     string    `yaml:"version" json:"version"`
	Build       string    `yaml:"build" json:"build"`
	MinOs       string    `yaml:"minOs,omitempty" json:"minOs,omitempty"`
	ReleasedAt  string    `yaml:"releasedAt,omitempty" json:"releasedAt,omitempty"`
	PublishedAt string    `yaml:"publishedAt,omitempty" json:"publishedAt,omitempty"`
	CdHash      string    `yaml:"cdHash" json:"cdHash"`
	File        AssetFile `yaml:"file" json:"file"`
}

// VersionRef identifies a bundle version in release notes.
type VersionRef struct {
	BundleId string `json:"bundleId"`
	Version  string `json:"version"`
	Build    string `json:"build"`
}

// ReleaseDiff summarizes changes included in a draft or published release.
type ReleaseDiff struct {
	Added             []VersionRef `json:"added,omitempty"`
	Removed           []VersionRef `json:"removed,omitempty"`
	CategoriesAdded   []string     `json:"categoriesAdded,omitempty"`
	CategoriesUpdated []string     `json:"categoriesUpdated,omitempty"`
	CategoriesRemoved []string     `json:"categoriesRemoved,omitempty"`
	TagsAdded         []string     `json:"tagsAdded,omitempty"`
	TagsUpdated       []string     `json:"tagsUpdated,omitempty"`
	TagsRemoved       []string     `json:"tagsRemoved,omitempty"`
	ProductsAdded     []string     `json:"productsAdded,omitempty"`
	ProductsUpdated   []string     `json:"productsUpdated,omitempty"`
	ProductsRemoved   []string     `json:"productsRemoved,omitempty"`
	BundlesUpdated    []string     `json:"bundlesUpdated,omitempty"`
}

// EntityChanges lists entity IDs added or updated in the working draft relative to the latest published release.
type EntityChanges struct {
	BundlesAdded      []string `json:"bundlesAdded,omitempty"`
	BundlesUpdated    []string `json:"bundlesUpdated,omitempty"`
	ProductsAdded     []string `json:"productsAdded,omitempty"`
	ProductsUpdated   []string `json:"productsUpdated,omitempty"`
	CategoriesAdded   []string `json:"categoriesAdded,omitempty"`
	CategoriesUpdated []string `json:"categoriesUpdated,omitempty"`
	TagsAdded         []string `json:"tagsAdded,omitempty"`
	TagsUpdated       []string `json:"tagsUpdated,omitempty"`
}

// IsEmpty reports whether the diff records any bundle, product, category, or tag changes.
func (d ReleaseDiff) IsEmpty() bool {
	return len(d.Added) == 0 &&
		len(d.Removed) == 0 &&
		len(d.CategoriesAdded) == 0 &&
		len(d.CategoriesUpdated) == 0 &&
		len(d.CategoriesRemoved) == 0 &&
		len(d.TagsAdded) == 0 &&
		len(d.TagsUpdated) == 0 &&
		len(d.TagsRemoved) == 0 &&
		len(d.ProductsAdded) == 0 &&
		len(d.ProductsUpdated) == 0 &&
		len(d.ProductsRemoved) == 0 &&
		len(d.BundlesUpdated) == 0
}

// DuplicateError reports that a candidate IPA duplicates an existing store version.
type DuplicateError struct {
	Kind     DuplicateKind
	BundleId string
	Existing Version
}

// ValidCdHash reports whether s is a lowercase 40-character hex CodeDirectory hash.
func ValidCdHash(s string) bool {
	return isLowerHex(s, cdHashHexLen)
}

// Clone returns a deep copy of idx so callers can mutate bundles, products, categories, versions, and tags safely.
func (idx Index) Clone() Index {
	out := idx
	if idx.Categories != nil {
		out.Categories = make([]Category, len(idx.Categories))
		for i, cat := range idx.Categories {
			cat.Name = cat.Name.Clone()
			cat.Aliases = slices.Clone(cat.Aliases)
			out.Categories[i] = cat
		}
	}
	if idx.Tags != nil {
		out.Tags = make([]Tag, len(idx.Tags))
		for i, tag := range idx.Tags {
			tag.Name = tag.Name.Clone()
			tag.Aliases = slices.Clone(tag.Aliases)
			out.Tags[i] = tag
		}
	}
	if idx.Products != nil {
		out.Products = make([]Product, len(idx.Products))
		for i, prod := range idx.Products {
			prod.Aliases = slices.Clone(prod.Aliases)
			prod.Categories = slices.Clone(prod.Categories)
			prod.Tags = slices.Clone(prod.Tags)
			out.Products[i] = prod
		}
	}
	if idx.Bundles != nil {
		out.Bundles = make([]Bundle, len(idx.Bundles))
		for i, b := range idx.Bundles {
			b.Aliases = slices.Clone(b.Aliases)
			b.Description = b.Description.Clone()
			b.Categories = slices.Clone(b.Categories)
			b.Tags = slices.Clone(b.Tags)
			b.Versions = slices.Clone(b.Versions)
			out.Bundles[i] = b
		}
	}
	return out
}

// Error returns a concise description of the version collision.
func (e *DuplicateError) Error() string {
	return fmt.Sprintf("duplicate %s for %s: existing %s (%s), cdHash %s", e.Kind, e.BundleId, e.Existing.Version, e.Existing.Build, e.Existing.CdHash)
}
