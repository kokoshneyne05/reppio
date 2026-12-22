package wire

import (
	"strings"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/storeindex"
)

// StoreSourceInfo describes one configured store catalog source and its sync status.
type StoreSourceInfo struct {
	Id          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Homepage    string     `json:"homepage"`
	ReleaseId   string     `json:"releaseId"`
	SyncedAt    string     `json:"syncedAt"`
	Syncing     bool       `json:"syncing"`
	Draft       bool       `json:"draft,omitempty"`
	Error       fault.Code `json:"error"`
	AppCount    int        `json:"appCount"`
}

// StoreListResult lists configured store sources and the default store identifier.
type StoreListResult struct {
	Stores   []StoreSourceInfo `json:"stores"`
	DefStore string            `json:"defStore"`
}

// StoreCategory describes one catalog category attached to an app or available in filters.
type StoreCategory struct {
	Id   string                   `json:"id"`
	Name storeindex.LocalizedText `json:"name"`
}

// StoreTag describes one public tag attached to a store catalog item or detail view.
type StoreTag struct {
	Id     string                   `json:"id"`
	Name   storeindex.LocalizedText `json:"name"`
	Color  storeindex.TagColor      `json:"color"`
	Weight int                      `json:"weight"`
}

// StoreFacets describes available filter facets computed from the store catalog index.
type StoreFacets struct {
	Countries     []string        `json:"countries"`
	CountryCounts map[string]int  `json:"countryCounts"`
	HasNoCountry  bool            `json:"hasNoCountry"`
	Categories    []StoreCategory `json:"categories"`
	Tags          []StoreTag      `json:"tags"`
}

// StoreCatalogItem describes one product or standalone bundle row in a store catalog page.
type StoreCatalogItem struct {
	Cursor       string          `json:"cursor"`
	Id           string          `json:"id"`
	ProductId    string          `json:"productId"`
	BundleId     string          `json:"bundleId"`
	AppId        string          `json:"appId"`
	Name         string          `json:"name"`
	ArtistName   string          `json:"artistName"`
	Icon         string          `json:"icon"`
	Country      string          `json:"country"`
	Categories   []StoreCategory `json:"categories"`
	Tags         []StoreTag      `json:"tags"`
	Version      string          `json:"version"`
	Build        string          `json:"build"`
	MinimumOs    string          `json:"minimumOs"`
	ReleasedAt   string          `json:"releasedAt"`
	PublishedAt  string          `json:"publishedAt"`
	Size         int64           `json:"size"`
	VersionCount int             `json:"versionCount"`
	InLibrary    bool            `json:"inLibrary"`
}

// StoreCatalogPage is one cursor page of store catalog items along with available filter facets.
type StoreCatalogPage struct {
	Total    int64              `json:"total"`
	Items    []StoreCatalogItem `json:"items"`
	Next     bool               `json:"next"`
	Previous bool               `json:"previous"`
	Facets   StoreFacets        `json:"facets"`
}

// StoreVersionOption describes one downloadable IPA build within a product or standalone bundle.
type StoreVersionOption struct {
	BundleId      string     `json:"bundleId"`
	BundleName    string     `json:"bundleName"`
	DeveloperName string     `json:"developerName"`
	DeveloperUrl  string     `json:"developerUrl"`
	AppId         string     `json:"appId"`
	Icon          string     `json:"icon"`
	Tags          []StoreTag `json:"tags,omitempty"`
	Version       string     `json:"version"`
	Build         string     `json:"build"`
	MinimumOs     string     `json:"minimumOs"`
	ReleasedAt    string     `json:"releasedAt"`
	CdHash        string     `json:"cdHash"`
	Sha256        string     `json:"sha256"`
	FilePath      string     `json:"filePath"`
	Size          int64      `json:"size"`
	InLibrary     bool       `json:"inLibrary"`
	Latest        bool       `json:"latest"`
}

// StoreAppVersions lists all available builds across a product's bundles or for one standalone bundle.
type StoreAppVersions struct {
	Id           string               `json:"id"`
	ProductId    string               `json:"productId"`
	BundleId     string               `json:"bundleId"`
	AppId        string               `json:"appId"`
	Name         string               `json:"name"`
	ArtistName   string               `json:"artistName"`
	DeveloperUrl string               `json:"developerUrl"`
	Icon         string               `json:"icon"`
	Country      string               `json:"country"`
	Categories   []StoreCategory      `json:"categories"`
	Tags         []StoreTag           `json:"tags"`
	Aliases      []string             `json:"aliases"`
	Downloads    uint64               `json:"downloads,omitempty"`
	Versions     []StoreVersionOption `json:"versions"`
}

// StoreVersionsRequest asks for available versions of selected catalog item identifiers.
type StoreVersionsRequest struct {
	StoreId string   `json:"storeId"`
	Ids     []string `json:"ids"`
}

// Validate checks the store identifier and distinct catalog item identifiers.
func (r StoreVersionsRequest) Validate() error {
	if !validOptionalStoreId(r.StoreId) || len(r.Ids) == 0 || !distinctStoreItemIds(r.Ids) {
		return fault.InvalidRequest
	}
	return nil
}

// StoreVersionsResult returns versions for the requested store items.
type StoreVersionsResult struct {
	Apps []StoreAppVersions `json:"apps"`
}

// StoreDownloadVersion selects a specific build by CdHash for one catalog item.
type StoreDownloadVersion struct {
	ItemId   string `json:"itemId,omitempty"`
	BundleId string `json:"bundleId"`
	CdHash   string `json:"cdHash"`
}

// StoreDownloadRequest queues selected store items (optionally pinning specific builds).
type StoreDownloadRequest struct {
	StoreId   string                 `json:"storeId"`
	Selection Selection              `json:"selection"`
	Versions  []StoreDownloadVersion `json:"versions"`
}

// Validate checks the store identifier, selection, and optional version overrides.
func (r StoreDownloadRequest) Validate() error {
	if !validOptionalStoreId(r.StoreId) {
		return fault.InvalidRequest
	}
	if err := r.Selection.For(StoreTable); err != nil {
		return err
	}
	if len(r.Versions) > MaxSelectionSize || r.Selection.Filter != nil && len(r.Versions) > 0 {
		return fault.InvalidRequest
	}
	seen := make(map[string]bool, len(r.Versions))
	for _, v := range r.Versions {
		key := v.ItemId
		if key == "" {
			key = v.BundleId
		}
		if !validStoreItemId(key) || !validBundleId(v.BundleId) || !storeindex.ValidCdHash(v.CdHash) || seen[key] {
			return fault.InvalidRequest
		}
		seen[key] = true
	}
	return nil
}

// StoreRefreshRequest forces an index refresh for the selected store (or the default store when empty).
type StoreRefreshRequest struct {
	StoreId string `json:"storeId"`
}

// Validate checks the optional store identifier.
func (r StoreRefreshRequest) Validate() error {
	return invalid(validOptionalStoreId(r.StoreId))
}

// ValidStoreId reports whether value is a canonical owner/repo store identifier.
func ValidStoreId(value string) bool {
	owner, repo, ok := strings.Cut(value, "/")
	return ok && ValidRepoPart(owner) && ValidRepoPart(repo)
}

func validOptionalStoreId(value string) bool {
	return value == "" || ValidStoreId(value)
}
