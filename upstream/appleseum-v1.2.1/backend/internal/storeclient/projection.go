package storeclient

import (
	"context"
	"slices"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

// BundleMetadata describes live store metadata resolved for one downloaded or queued store bundle.
type BundleMetadata struct {
	StoreId           string
	ProductId         string
	ProductName       string
	ProductIcon       string
	ProductIconName   string
	BundleIcon        string
	BundleIconName    string
	Country           string
	Categories        []wire.StoreCategory
	Tags              []wire.StoreTag
	BundleTags        []wire.StoreTag
	BundleDescription storeindex.LocalizedText
}

func buildProjectionRows(cat *catalogCache) []db.StoreBundleProjection {
	if cat == nil || len(cat.entries) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(cat.byBundle))
	rows := make([]db.StoreBundleProjection, 0, len(cat.byBundle))
	for _, ce := range cat.entries {
		searchNorm := ce.searchDoc.IndexNorm()
		searchCompact := ce.searchDoc.IndexCompact()
		for _, mv := range ce.versions {
			bid := mv.bundle.Id
			if bid == "" || seen[bid] {
				continue
			}
			seen[bid] = true
			rows = append(rows, db.StoreBundleProjection{
				BundleId:      bid,
				ProductId:     ce.productId,
				DisplayName:   ce.name,
				SearchNorm:    searchNorm,
				SearchCompact: searchCompact,
			})
		}
	}
	return rows
}

func (s *Service) projectStore(ctx context.Context, storeId string, cat *catalogCache) error {
	if s.db == nil || storeId == "" {
		return nil
	}
	rows := buildProjectionRows(cat)
	if err := s.db.ReplaceStoreProjection(context.WithoutCancel(ctx), storeId, rows); err != nil {
		s.report("store_projection_sync", err)
		return err
	}
	return nil
}

// EnsureProjections refreshes in-process snapshot store projections (such as local/draft)
// when their revision has changed since the last SQL projection update.
func (s *Service) EnsureProjections(ctx context.Context) {
	if s == nil {
		return
	}
	for _, id := range s.order {
		entry := s.stores[id]
		if entry != nil && entry.cfg.LocalSnapshot != nil {
			_, _, _, _, _ = s.localSnapshot(ctx, entry)
		}
	}
}

func (s *Service) lookupBundle(ctx context.Context, storeId, bundleId string) (BundleMetadata, bool) {
	entry, ok := s.stores[storeId]
	if !ok || entry == nil {
		return BundleMetadata{}, false
	}
	var cat *catalogCache
	if entry.cfg.LocalSnapshot != nil {
		entry.mu.RLock()
		cat = entry.localCatalog
		entry.mu.RUnlock()
		if cat == nil {
			_, c, _, _, err := s.localSnapshot(ctx, entry)
			if err != nil {
				return BundleMetadata{}, false
			}
			cat = c
		}
	} else {
		entry.mu.RLock()
		cat = entry.catalog
		entry.mu.RUnlock()
	}
	if cat == nil {
		return BundleMetadata{}, false
	}
	pos, ok := cat.byBundle[bundleId]
	if !ok || pos < 0 || pos >= len(cat.entries) {
		return BundleMetadata{}, false
	}
	ce := cat.entries[pos]
	cats := slices.Clone(ce.categories)
	if cats == nil {
		cats = []wire.StoreCategory{}
	}
	tags := slices.Clone(ce.tags)
	if tags == nil {
		tags = []wire.StoreTag{}
	}
	var bundleTags []wire.StoreTag
	if ce.productId != "" {
		if bTags := cat.bundleTags[bundleId]; len(bTags) > 0 {
			bundleTags = slices.Clone(bTags)
		}
	}
	return BundleMetadata{
		StoreId:           storeId,
		ProductId:         ce.productId,
		ProductName:       ce.name,
		ProductIcon:       storeIconUrl(storeId, ce.icon),
		ProductIconName:   ce.icon,
		BundleIcon:        storeIconUrl(storeId, cat.bundleIcons[bundleId]),
		BundleIconName:    cat.bundleIcons[bundleId],
		Country:           ce.country,
		Categories:        cats,
		Tags:              tags,
		BundleTags:        bundleTags,
		BundleDescription: cat.bundleDescriptions[bundleId].Clone(),
	}, true
}

// ResolveBundle returns live store metadata for bundleId from sourceStore, falling back to defStoreId.
func (s *Service) ResolveBundle(ctx context.Context, sourceStore, bundleId string) (BundleMetadata, bool) {
	if s == nil || bundleId == "" {
		return BundleMetadata{}, false
	}
	if sourceStore != "" {
		if meta, ok := s.lookupBundle(ctx, sourceStore, bundleId); ok {
			return meta, true
		}
	}
	if s.defStoreId != "" && s.defStoreId != sourceStore {
		if meta, ok := s.lookupBundle(ctx, s.defStoreId, bundleId); ok {
			return meta, true
		}
	}
	return BundleMetadata{}, false
}
