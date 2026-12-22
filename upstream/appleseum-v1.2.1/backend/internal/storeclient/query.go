package storeclient

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/hyperion-cs/appleseum/applekit/ipa"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/paging"
	"appleseum/backend/internal/searchnorm"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

const (
	maxCursorTextLength = 4_096
)

type mergedVersion struct {
	bundle storeindex.Bundle
	ver    storeindex.Version
}

type catalogEntry struct {
	id          string
	productId   string
	name        string
	nameKey     string
	icon        string
	country     string
	categories  []wire.StoreCategory
	catSet      map[string]bool
	tags        []wire.StoreTag
	tagSet      map[string]bool
	aliases     []string
	nameField   searchnorm.Field
	aliasFields []searchnorm.Field
	searchDoc   searchnorm.Doc
	versions    []mergedVersion
	latest      mergedVersion
	publishedAt string
	downloads   uint64
}

type catalogCache struct {
	entries            []catalogEntry
	byId               map[string]catalogEntry
	byBundle           map[string]int
	bundleIcons        map[string]string
	bundleTags         map[string][]wire.StoreTag
	bundleDescriptions map[string]storeindex.LocalizedText
	facets             wire.StoreFacets
	hasStats           bool
}

type storeRow struct {
	entry     catalogEntry
	inLibrary bool
	rank      int
}

type storeDownloadChoice struct {
	bundleId string
	cdHash   string
}

// Stores lists all configured store sources and their cached sync state.
func (s *Service) Stores(ctx context.Context) wire.StoreListResult {
	out := make([]wire.StoreSourceInfo, 0, len(s.order))
	for _, id := range s.order {
		entry := s.stores[id]
		if entry.cfg.Draft && entry.cfg.LocalSnapshot != nil {
			idx, _, _, info, err := s.localSnapshot(ctx, entry)
			if err != nil || idx == nil {
				continue
			}
			out = append(out, info)
			continue
		}
		out = append(out, s.snapshotInfo(ctx, entry))
	}
	return wire.StoreListResult{
		Stores:   out,
		DefStore: s.defStoreId,
	}
}

// IconFile resolves a cached store icon path after validating storeId and icon filename.
func (s *Service) IconFile(ctx context.Context, storeId, name string) (string, error) {
	entry, err := s.resolveEntry(storeId)
	if err != nil {
		return "", err
	}
	if !storeindex.ValidIconName(name) {
		return "", fault.NotFound
	}
	iconsDir := filepath.Join(entry.dir, iconsCacheDirName)
	if entry.cfg.LocalSnapshot != nil {
		entry.mu.RLock()
		iconsDir = entry.localIconsDir
		entry.mu.RUnlock()
		if iconsDir == "" {
			snap, snapErr := entry.cfg.LocalSnapshot(ctx)
			if snapErr != nil {
				return "", snapErr
			}
			iconsDir = snap.IconsDir
		}
	}
	if iconsDir == "" {
		return "", fault.NotFound
	}
	path := filepath.Join(iconsDir, name)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", fault.NotFound
	}
	return path, nil
}

// Catalog returns one cursor page of products and standalone bundles matching q, along with full store facets.
func (s *Service) Catalog(ctx context.Context, scope db.Scope, storeId string, q db.Query) (wire.StoreCatalogPage, error) {
	entry, _, cache, _, err := s.resolveCatalog(ctx, storeId)
	if err != nil {
		return wire.StoreCatalogPage{}, err
	}
	sortKey, err := validateStoreSort(q, cache.hasStats)
	if err != nil {
		return wire.StoreCatalogPage{}, err
	}
	matcher, err := s.libraryMatcher(ctx, scope)
	if err != nil {
		return wire.StoreCatalogPage{}, err
	}
	rows := filterCatalogRows(cache, matcher, q.Search, q.Countries, q.Categories, q.Tags)
	slices.SortFunc(rows, func(a, b storeRow) int {
		c := compareCatalogRows(a, b, sortKey, q.Desc)
		if q.Page.Back {
			return -c
		}
		return c
	})

	total := int64(len(rows))
	filtered := rows
	if q.Page.After != nil {
		filtered = filterAfterCursor(rows, sortKey, q.Desc, q.Page.Back, *q.Page.After)
	}
	if len(filtered) == 0 && q.Page.After != nil {
		// Fall back to the edge page when cursor rows disappeared.
		fallback := paging.Page{Limit: q.Page.Limit, Back: !q.Page.Back}
		rowsReversed := slices.Clone(rows)
		slices.Reverse(rowsReversed)
		filtered = rowsReversed
		q.Page = fallback
	}

	next := len(filtered) > q.Page.Limit
	previous := q.Page.After != nil && len(filtered) > 0
	if next {
		filtered = filtered[:q.Page.Limit]
	}
	if q.Page.Back {
		slices.Reverse(filtered)
		next, previous = previous, next
	}

	items := make([]wire.StoreCatalogItem, len(filtered))
	for i, r := range filtered {
		items[i] = buildCatalogItem(entry.cfg.Id, r, sortKey)
	}
	return wire.StoreCatalogPage{
		Total:    total,
		Items:    items,
		Next:     next,
		Previous: previous,
		Facets:   cache.facets,
	}, nil
}

// Select resolves either explicit catalog item IDs or a search/facet filter against the store index.
func (s *Service) Select(ctx context.Context, storeId string, input wire.Selection) ([]string, error) {
	_, _, cache, _, err := s.resolveCatalog(ctx, storeId)
	if err != nil {
		return nil, err
	}
	return selectFromCache(cache, input)
}

// Versions returns available builds for the requested catalog items, marking builds already in scope.
func (s *Service) Versions(ctx context.Context, scope db.Scope, req wire.StoreVersionsRequest) (wire.StoreVersionsResult, error) {
	entry, _, cache, _, err := s.resolveCatalog(ctx, req.StoreId)
	if err != nil {
		return wire.StoreVersionsResult{}, err
	}
	matcher, err := s.libraryMatcher(ctx, scope)
	if err != nil {
		return wire.StoreVersionsResult{}, err
	}
	apps := make([]wire.StoreAppVersions, 0, len(req.Ids))
	for _, id := range req.Ids {
		ce, ok := cache.byId[id]
		if !ok {
			return wire.StoreVersionsResult{}, fault.NotFound
		}
		versions := make([]wire.StoreVersionOption, len(ce.versions))
		for i, mv := range ce.versions {
			verIcon := mv.bundle.Icon
			if verIcon == "" {
				verIcon = ce.icon
			}
			var verTags []wire.StoreTag
			if ce.productId != "" {
				if bTags := cache.bundleTags[mv.bundle.Id]; len(bTags) > 0 {
					verTags = slices.Clone(bTags)
				}
			}
			versions[i] = wire.StoreVersionOption{
				BundleId:      mv.bundle.Id,
				BundleName:    mv.bundle.Name,
				DeveloperName: mv.bundle.DeveloperName,
				DeveloperUrl:  formatDeveloperUrl(mv.bundle.DeveloperId),
				AppId:         formatUintPositive(mv.bundle.AppStoreId),
				Icon:          storeIconUrl(entry.cfg.Id, verIcon),
				Tags:          verTags,
				Version:       mv.ver.Version,
				Build:         mv.ver.Build,
				MinimumOs:     mv.ver.MinOs,
				ReleasedAt:    mv.ver.ReleasedAt,
				CdHash:        mv.ver.CdHash,
				Sha256:        mv.ver.File.Sha256,
				FilePath:      mv.ver.File.Path,
				Size:          int64(mv.ver.File.Size),
				InLibrary:     matcher.hasVersion(mv.bundle.Id, mv.ver),
				Latest:        i == 0,
			}
		}
		apps = append(apps, wire.StoreAppVersions{
			Id:           ce.id,
			ProductId:    ce.productId,
			BundleId:     ce.latest.bundle.Id,
			AppId:        formatUintPositive(ce.latest.bundle.AppStoreId),
			Name:         ce.name,
			ArtistName:   ce.latest.bundle.DeveloperName,
			DeveloperUrl: formatDeveloperUrl(ce.latest.bundle.DeveloperId),
			Icon:         storeIconUrl(entry.cfg.Id, ce.icon),
			Country:      ce.country,
			Categories:   ce.categories,
			Tags:         ce.tags,
			Aliases:      ce.aliases,
			Downloads:    ce.downloads,
			Versions:     versions,
		})
	}
	return wire.StoreVersionsResult{Apps: apps}, nil
}

// QueueDownloads validates selected catalog items/versions from the store and queues them for HTTP download.
func (s *Service) QueueDownloads(ctx context.Context, scope db.Scope, sessionId string, req wire.StoreDownloadRequest) error {
	entry, idx, cache, iconsDir, err := s.resolveCatalog(ctx, req.StoreId)
	if err != nil {
		return err
	}
	itemIds, err := selectFromCache(cache, req.Selection)
	if err != nil {
		return err
	}
	if len(itemIds) == 0 {
		return fault.NotFound
	}
	selectedSet := make(map[string]bool, len(itemIds))
	for _, id := range itemIds {
		selectedSet[id] = true
	}
	chosenVer := make(map[string]storeDownloadChoice, len(req.Versions))
	for _, v := range req.Versions {
		key := v.ItemId
		if key == "" {
			key = v.BundleId
		}
		if !selectedSet[key] {
			return fault.InvalidRequest
		}
		chosenVer[key] = storeDownloadChoice{bundleId: v.BundleId, cdHash: v.CdHash}
	}

	filesBase := strings.TrimRight(idx.Store.FilesUrl, "/")
	inputs := make([]db.StoreDownloadInput, 0, len(itemIds))
	for _, itemId := range itemIds {
		ce, ok := cache.byId[itemId]
		if !ok || len(ce.versions) == 0 {
			return fault.NotFound
		}
		mv := ce.latest
		if choice, hasChoice := chosenVer[itemId]; hasChoice {
			matched := false
			for _, candidate := range ce.versions {
				if candidate.bundle.Id == choice.bundleId && candidate.ver.CdHash == choice.cdHash {
					mv = candidate
					matched = true
					break
				}
			}
			if !matched {
				return fault.InvalidRequest
			}
		}
		var appId int64
		if mv.bundle.AppStoreId > 0 && mv.bundle.AppStoreId <= math.MaxInt64 {
			appId = int64(mv.bundle.AppStoreId)
		} else {
			appId = library.ImportedAppId(mv.bundle.Id)
		}
		iconName := mv.bundle.Icon
		if iconName == "" {
			iconName = ce.icon
		}
		var iconPath string
		if iconsDir != "" && storeindex.ValidIconName(iconName) {
			iconPath = filepath.Join(iconsDir, iconName)
		}
		inputs = append(inputs, db.StoreDownloadInput{
			Id:         db.NewId(),
			StoreId:    entry.cfg.Id,
			Name:       mv.bundle.Name,
			Bundle:     mv.bundle.Id,
			Version:    mv.ver.Version,
			Build:      mv.ver.Build,
			MinOs:      mv.ver.MinOs,
			ReleasedAt: mv.ver.ReleasedAt,
			CdHash:     mv.ver.CdHash,
			Url:        filesBase + "/" + strings.TrimLeft(mv.ver.File.Path, "/"),
			Sha256:     mv.ver.File.Sha256,
			IconPath:   iconPath,
			AppId:      appId,
			Size:       int64(mv.ver.File.Size),
		})
	}
	enqueued, err := s.db.EnqueueStoreDownloads(ctx, scope, sessionId, inputs)
	if err != nil {
		return err
	}
	if enqueued > 0 {
		s.Wake()
	}
	return nil
}

func selectFromCache(cache *catalogCache, input wire.Selection) ([]string, error) {
	if f := input.Filter; f != nil {
		rows := filterCatalogRows(cache, nil, f.Query, f.Countries, f.Categories, f.Tags)
		if len(rows) > wire.MaxSelectionSize {
			return nil, fault.SelectionTooLarge
		}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.entry.id
		}
		return ids, nil
	}
	for _, id := range input.Ids {
		if _, ok := cache.byId[id]; !ok {
			return nil, fault.NotFound
		}
	}
	return slices.Clone(input.Ids), nil
}

type libraryMatcher struct {
	bundles  map[string]bool
	versions map[string][]db.StoreLibraryEntry
}

func (m *libraryMatcher) hasEntry(ce catalogEntry) bool {
	if m == nil {
		return false
	}
	for _, mv := range ce.versions {
		if m.bundles[mv.bundle.Id] {
			return true
		}
	}
	return false
}

func (m *libraryMatcher) hasVersion(bundleId string, ver storeindex.Version) bool {
	if m == nil {
		return false
	}
	for _, entry := range m.versions[bundleId] {
		if entry.CdHash != "" && entry.CdHash == ver.CdHash {
			return true
		}
		if entry.CdHash == "" && entry.ShownVersion == ver.Version && (ver.Build == "" || entry.Version == ver.Build) {
			return true
		}
	}
	return false
}

func (s *Service) libraryMatcher(ctx context.Context, scope db.Scope) (*libraryMatcher, error) {
	entries, err := s.db.StoreLibrarySnapshot(ctx, scope)
	if err != nil {
		return nil, err
	}
	m := &libraryMatcher{
		bundles:  make(map[string]bool, len(entries)),
		versions: make(map[string][]db.StoreLibraryEntry, len(entries)),
	}
	for _, e := range entries {
		m.bundles[e.Bundle] = true
		m.versions[e.Bundle] = append(m.versions[e.Bundle], e)
	}
	return m, nil
}

func buildCatalogCache(idx *storeindex.Index, bundleStats map[string]uint64) *catalogCache {
	cache := &catalogCache{
		byId:               make(map[string]catalogEntry),
		byBundle:           make(map[string]int),
		bundleIcons:        make(map[string]string),
		bundleTags:         make(map[string][]wire.StoreTag),
		bundleDescriptions: make(map[string]storeindex.LocalizedText),
		hasStats:           len(bundleStats) > 0,
		facets: wire.StoreFacets{
			Countries:     []string{},
			CountryCounts: make(map[string]int),
			Categories:    []wire.StoreCategory{},
			Tags:          []wire.StoreTag{},
		},
	}
	if idx == nil {
		return cache
	}

	catById := make(map[string]storeindex.Category, len(idx.Categories))
	for _, c := range idx.Categories {
		catById[c.Id] = c
	}
	tagById := make(map[string]storeindex.Tag, len(idx.Tags))
	for _, t := range idx.Tags {
		tagById[t.Id] = t
	}
	bundlesByProd := make(map[string][]storeindex.Bundle)
	var standalone []storeindex.Bundle
	for _, b := range idx.Bundles {
		if len(b.Versions) == 0 {
			continue
		}
		if len(b.Tags) > 0 {
			if bTags, _, _, _ := resolveTags(b.Tags, tagById); len(bTags) > 0 {
				cache.bundleTags[b.Id] = bTags
			}
		}
		if len(b.Description) > 0 {
			cache.bundleDescriptions[b.Id] = b.Description.Clone()
		}
		if b.ProductId != "" {
			bundlesByProd[b.ProductId] = append(bundlesByProd[b.ProductId], b)
		} else {
			standalone = append(standalone, b)
		}
	}

	// Collator created locally per cache build so concurrent reads stay data-race free.
	collator := collate.New(language.Russian, collate.IgnoreCase, collate.Numeric)
	var keyBuf collate.Buffer
	encodeNameKey := func(name string) string {
		keyBuf.Reset()
		key := collator.KeyFromString(&keyBuf, name)
		return string(nameScriptBucket(name)) + hex.EncodeToString(key)
	}
	catSortKey := make(map[string]string, len(idx.Categories))
	for _, c := range idx.Categories {
		catSortKey[c.Id] = encodeNameKey(c.Name.Primary())
	}

	appendEntry := func(ce catalogEntry) {
		ce.nameKey = encodeNameKey(ce.name)
		pos := len(cache.entries)
		seenBundles := make(map[string]bool, len(ce.versions))
		for _, mv := range ce.versions {
			bid := mv.bundle.Id
			if bid == "" {
				continue
			}
			if _, seen := cache.byBundle[bid]; !seen {
				cache.byBundle[bid] = pos
			}
			if mv.bundle.Icon != "" && cache.bundleIcons[bid] == "" {
				cache.bundleIcons[bid] = mv.bundle.Icon
			}
			if !seenBundles[bid] {
				seenBundles[bid] = true
				ce.downloads += bundleStats[bid]
			}
			if mv.ver.PublishedAt > ce.publishedAt {
				ce.publishedAt = mv.ver.PublishedAt
			}
		}
		cache.entries = append(cache.entries, ce)
		cache.byId[ce.id] = ce
	}

	for _, prod := range idx.Products {
		members := bundlesByProd[prod.Id]
		if len(members) == 0 {
			continue
		}
		allVers := make([]mergedVersion, 0)
		for _, b := range members {
			for _, v := range b.Versions {
				allVers = append(allVers, mergedVersion{bundle: b, ver: v})
			}
		}
		slices.SortFunc(allVers, compareMergedVersionsNewestFirst)
		latest := allVers[0]
		icon := prod.Icon
		country := prod.Country

		searchFields := []string{prod.Name}
		searchFields = append(searchFields, prod.Aliases...)
		for _, b := range members {
			searchFields = appendBundleSearchFields(searchFields, b, false)
		}

		cats, catSet, catSearch, catAliases := resolveCategories(prod.Categories, catById, catSortKey)
		tags, tagSet, tagSearch, tagAliases := resolveTags(prod.Tags, tagById)
		searchFields = append(searchFields, catSearch...)
		searchFields = append(searchFields, tagSearch...)

		aliases := collectUniqueStrings(prod.Aliases, catAliases, tagAliases)
		appendEntry(catalogEntry{
			id:          "product:" + prod.Id,
			productId:   prod.Id,
			name:        prod.Name,
			icon:        icon,
			country:     country,
			categories:  cats,
			catSet:      catSet,
			tags:        tags,
			tagSet:      tagSet,
			aliases:     aliases,
			nameField:   searchnorm.PrepareField(prod.Name),
			aliasFields: searchnorm.PrepareFields(prod.Aliases),
			searchDoc:   searchnorm.PrepareDoc(searchFields...),
			versions:    allVers,
			latest:      latest,
		})
	}

	for _, b := range standalone {
		allVers := make([]mergedVersion, len(b.Versions))
		for i, v := range b.Versions {
			allVers[i] = mergedVersion{bundle: b, ver: v}
		}
		slices.SortFunc(allVers, compareMergedVersionsNewestFirst)
		latest := allVers[0]
		cats, catSet, catSearch, catAliases := resolveCategories(b.Categories, catById, catSortKey)
		tags, tagSet, tagSearch, tagAliases := resolveTags(b.Tags, tagById)
		searchFields := appendBundleSearchFields(nil, b, true)
		searchFields = append(searchFields, catSearch...)
		searchFields = append(searchFields, tagSearch...)

		aliases := collectUniqueStrings(b.Aliases, catAliases, tagAliases)
		appendEntry(catalogEntry{
			id:          b.Id,
			name:        b.Name,
			icon:        b.Icon,
			country:     b.Country,
			categories:  cats,
			catSet:      catSet,
			tags:        tags,
			tagSet:      tagSet,
			aliases:     aliases,
			nameField:   searchnorm.PrepareField(b.Name),
			aliasFields: searchnorm.PrepareFields(b.Aliases),
			searchDoc:   searchnorm.PrepareDoc(searchFields...),
			versions:    allVers,
			latest:      latest,
		})
	}

	// Build facets from the full unfiltered catalog.
	countryCounts := make(map[string]int)
	usedCats := make(map[string]wire.StoreCategory)
	usedTags := make(map[string]wire.StoreTag)
	for _, ce := range cache.entries {
		if ce.country == "" {
			cache.facets.HasNoCountry = true
		} else {
			countryCounts[ce.country]++
		}
		for _, c := range ce.categories {
			usedCats[c.Id] = c
		}
		for _, t := range ce.tags {
			usedTags[t.Id] = t
		}
	}
	cache.facets.CountryCounts = countryCounts
	for c := range countryCounts {
		cache.facets.Countries = append(cache.facets.Countries, c)
	}
	slices.SortFunc(cache.facets.Countries, func(a, b string) int {
		if c := cmp.Compare(countryCounts[b], countryCounts[a]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	for _, c := range usedCats {
		cache.facets.Categories = append(cache.facets.Categories, c)
	}
	slices.SortFunc(cache.facets.Categories, func(a, b wire.StoreCategory) int {
		if c := cmp.Compare(catSortKey[a.Id], catSortKey[b.Id]); c != 0 {
			return c
		}
		return cmp.Compare(a.Id, b.Id)
	})
	for _, t := range usedTags {
		cache.facets.Tags = append(cache.facets.Tags, t)
	}
	slices.SortFunc(cache.facets.Tags, compareStoreTags)

	return cache
}

func nameScriptBucket(name string) byte {
	for _, r := range name {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.In(r, unicode.Cyrillic) {
			return '0'
		}
		return '1'
	}
	return '1'
}

func compareMergedVersionsNewestFirst(a, b mergedVersion) int {
	if c := storeindex.CompareVersionsNewestFirst(a.ver, b.ver); c != 0 {
		return c
	}
	return cmp.Compare(a.bundle.Id, b.bundle.Id)
}

func resolveCategories(ids []string, catById map[string]storeindex.Category, catSortKey map[string]string) ([]wire.StoreCategory, map[string]bool, []string, []string) {
	set := make(map[string]bool, len(ids))
	out := make([]wire.StoreCategory, 0, len(ids))
	var searchFields []string
	var aliases []string
	for _, cid := range ids {
		if set[cid] {
			continue
		}
		cat, ok := catById[cid]
		if !ok {
			continue
		}
		set[cid] = true
		out = append(out, wire.StoreCategory{Id: cat.Id, Name: cat.Name.Clone()})
		searchFields = append(searchFields, cat.Name.Values()...)
		searchFields = append(searchFields, cat.Aliases...)
		aliases = append(aliases, cat.Aliases...)
	}
	slices.SortFunc(out, func(a, b wire.StoreCategory) int {
		if c := cmp.Compare(catSortKey[a.Id], catSortKey[b.Id]); c != 0 {
			return c
		}
		return cmp.Compare(a.Id, b.Id)
	})
	return out, set, searchFields, aliases
}

func resolveTags(ids []string, tagById map[string]storeindex.Tag) ([]wire.StoreTag, map[string]bool, []string, []string) {
	set := make(map[string]bool, len(ids))
	out := make([]wire.StoreTag, 0, len(ids))
	var searchFields []string
	var aliases []string
	for _, tid := range ids {
		if set[tid] {
			continue
		}
		tag, ok := tagById[tid]
		if !ok {
			continue
		}
		set[tid] = true
		out = append(out, wire.StoreTag{
			Id:     tag.Id,
			Name:   tag.Name.Clone(),
			Color:  storeindex.NormalizeTagColor(tag.Color),
			Weight: tag.Weight,
		})
		searchFields = append(searchFields, tag.Name.Values()...)
		searchFields = append(searchFields, tag.Aliases...)
		aliases = append(aliases, tag.Aliases...)
	}
	slices.SortFunc(out, compareStoreTags)
	return out, set, searchFields, aliases
}

func appendBundleSearchFields(dst []string, b storeindex.Bundle, includeAliases bool) []string {
	dst = append(dst, b.Name, b.Id, b.DeveloperName)
	if b.AppStoreId > 0 {
		dst = append(dst, strconv.FormatUint(b.AppStoreId, 10))
	}
	if includeAliases {
		dst = append(dst, b.Aliases...)
	}
	return dst
}

func compareStoreTags(a, b wire.StoreTag) int {
	return storeindex.CompareTagOrder(a.Weight, a.Name.Primary(), a.Id, b.Weight, b.Name.Primary(), b.Id)
}

func collectUniqueStrings(groups ...[]string) []string {
	out := []string{}
	seen := make(map[string]bool)
	for _, g := range groups {
		for _, raw := range g {
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, trimmed)
		}
	}
	return out
}

func filterCatalogRows(cache *catalogCache, matcher *libraryMatcher, rawQuery string, countries, categories, tags []string) []storeRow {
	query := searchnorm.PrepareQuery(rawQuery)
	if strings.TrimSpace(rawQuery) != "" && query.Norm == "" {
		return nil
	}

	var wantCountry map[string]bool
	wantNoCountry := false
	if len(countries) > 0 {
		wantCountry = make(map[string]bool, len(countries))
		for _, c := range countries {
			if c == "none" {
				wantNoCountry = true
			} else {
				wantCountry[c] = true
			}
		}
	}
	var wantCategory map[string]bool
	if len(categories) > 0 {
		wantCategory = make(map[string]bool, len(categories))
		for _, cid := range categories {
			wantCategory[cid] = true
		}
	}
	var wantTag map[string]bool
	if len(tags) > 0 {
		wantTag = make(map[string]bool, len(tags))
		for _, tid := range tags {
			wantTag[tid] = true
		}
	}

	rows := make([]storeRow, 0, len(cache.entries))
	for _, ce := range cache.entries {
		if !ce.searchDoc.Matches(query) {
			continue
		}
		if len(countries) > 0 {
			if ce.country == "" {
				if !wantNoCountry {
					continue
				}
			} else if !wantCountry[ce.country] {
				continue
			}
		}
		if wantCategory != nil && !matchesAnyKey(ce.catSet, wantCategory) {
			continue
		}
		if wantTag != nil && !matchesAnyKey(ce.tagSet, wantTag) {
			continue
		}
		rank := 0
		if query.Norm != "" {
			rank = searchnorm.RelevanceRank(ce.nameField, ce.aliasFields, ce.searchDoc, query)
		}
		rows = append(rows, storeRow{
			entry:     ce,
			inLibrary: matcher.hasEntry(ce),
			rank:      rank,
		})
	}
	return rows
}

func matchesAnyKey(have, want map[string]bool) bool {
	for k := range want {
		if have[k] {
			return true
		}
	}
	return false
}

func validateStoreSort(q db.Query, hasStats bool) (sortKey string, err error) {
	sortKey = q.Sort
	numeric := false
	defSort := "name"
	if hasStats {
		defSort = "popularity"
	}
	switch sortKey {
	case "", "popularity":
		sortKey = defSort
	case "name":
	case "relevance":
		if strings.TrimSpace(q.Search) == "" {
			sortKey = defSort
		}
	case "releasedAt":
	case "publishedAt":
	case "size":
		numeric = true
	default:
		return "", fault.InvalidRequest
	}
	if after := q.Page.After; after != nil {
		_, isNum := after.Value.(float64)
		text, isText := after.Value.(string)
		if after.Id == "" || !wire.Text(after.Id, wire.MaxBundleIdLength) || numeric != isNum || (!numeric && (!isText || !wire.Text(text, maxCursorTextLength))) {
			return "", fault.InvalidRequest
		}
	}
	return sortKey, nil
}

func popularityKey(entry catalogEntry) string {
	return fmt.Sprintf("%020d:%s", math.MaxUint64-entry.downloads, entry.nameKey)
}

func storeSortValue(r storeRow, sortKey string) (text string, num float64) {
	switch sortKey {
	case "size":
		return "", float64(r.entry.latest.ver.File.Size)
	case "releasedAt":
		return r.entry.latest.ver.ReleasedAt, 0
	case "publishedAt":
		if r.entry.publishedAt == "" {
			return "", 0
		}
		return r.entry.publishedAt + "|" + popularityKey(r.entry), 0
	case "popularity":
		return popularityKey(r.entry), 0
	case "relevance":
		return fmt.Sprintf("%02d:%s", r.rank, popularityKey(r.entry)), 0
	default:
		return r.entry.nameKey, 0
	}
}

func compareNullsLast(aText, bText string) (int, bool) {
	aHas, bHas := aText != "", bText != ""
	if aHas == bHas {
		return 0, aHas
	}
	if aHas {
		return -1, false
	}
	return 1, false
}

func compareCatalogRows(a, b storeRow, sortKey string, desc bool) int {
	aText, aNum := storeSortValue(a, sortKey)
	bText, bNum := storeSortValue(b, sortKey)
	return compareKeyValues(aText, aNum, a.entry.id, bText, bNum, b.entry.id, sortKey, desc)
}

func compareKeyValues(aText string, aNum float64, aId, bText string, bNum float64, bId, sortKey string, desc bool) int {
	switch sortKey {
	case "releasedAt", "publishedAt":
		diff, bothPresent := compareNullsLast(aText, bText)
		if diff != 0 {
			return diff
		}
		if bothPresent {
			aMain, aTie, _ := strings.Cut(aText, "|")
			bMain, bTie, _ := strings.Cut(bText, "|")
			if c := cmp.Compare(aMain, bMain); c != 0 {
				if desc {
					return -c
				}
				return c
			}
			if c := cmp.Compare(aTie, bTie); c != 0 {
				return c
			}
		}
	case "size":
		if c := cmp.Compare(aNum, bNum); c != 0 {
			if desc {
				return -c
			}
			return c
		}
	default:
		if c := cmp.Compare(aText, bText); c != 0 {
			if desc {
				return -c
			}
			return c
		}
	}
	c := cmp.Compare(aId, bId)
	if desc {
		return -c
	}
	return c
}

func filterAfterCursor(rows []storeRow, sortKey string, desc, back bool, after paging.Key) []storeRow {
	afterNum, _ := after.Value.(float64)
	afterText, _ := after.Value.(string)
	out := make([]storeRow, 0, len(rows))
	for _, r := range rows {
		rText, rNum := storeSortValue(r, sortKey)
		c := compareKeyValues(rText, rNum, r.entry.id, afterText, afterNum, after.Id, sortKey, desc)
		if back {
			c = -c
		}
		if c > 0 {
			out = append(out, r)
		}
	}
	return out
}

func buildCatalogItem(storeId string, r storeRow, sortKey string) wire.StoreCatalogItem {
	ce := r.entry
	var cursorVal any
	if sortKey == "size" {
		_, num := storeSortValue(r, sortKey)
		cursorVal = num
	} else {
		text, _ := storeSortValue(r, sortKey)
		cursorVal = text
	}
	return wire.StoreCatalogItem{
		Cursor:       paging.Token(paging.Key{Id: ce.id, Value: cursorVal}),
		Id:           ce.id,
		ProductId:    ce.productId,
		BundleId:     ce.latest.bundle.Id,
		AppId:        formatUintPositive(ce.latest.bundle.AppStoreId),
		Name:         ce.name,
		ArtistName:   ce.latest.bundle.DeveloperName,
		Icon:         storeIconUrl(storeId, ce.icon),
		Country:      ce.country,
		Categories:   ce.categories,
		Tags:         ce.tags,
		Version:      ce.latest.ver.Version,
		Build:        ce.latest.ver.Build,
		MinimumOs:    ce.latest.ver.MinOs,
		ReleasedAt:   ce.latest.ver.ReleasedAt,
		PublishedAt:  ce.publishedAt,
		Size:         int64(ce.latest.ver.File.Size),
		VersionCount: len(ce.versions),
		InLibrary:    r.inLibrary,
	}
}

func formatUintPositive(v uint64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatUint(v, 10)
}

func formatDeveloperUrl(devId uint64) string {
	if devId == 0 || devId > math.MaxInt64 {
		return ""
	}
	return ipa.DeveloperUrl(int64(devId))
}

func storeIconUrl(storeId, icon string) string {
	if !storeindex.ValidIconName(icon) {
		return ""
	}
	return "/api/store/icons/" + storeId + "/" + icon
}
