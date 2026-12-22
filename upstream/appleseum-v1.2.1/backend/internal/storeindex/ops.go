package storeindex

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FindBundle locates bundleId in a sorted idx.Bundles slice using binary search.
func FindBundle(idx Index, bundleId string) (Bundle, int, bool) {
	pos, found := slices.BinarySearchFunc(idx.Bundles, bundleId, func(b Bundle, target string) int {
		return strings.Compare(b.Id, target)
	})
	if !found {
		return Bundle{}, -1, false
	}
	return idx.Bundles[pos], pos, true
}

func findById[T any](items []T, id string, getId func(T) string) (T, int, bool) {
	if id == "" {
		var zero T
		return zero, -1, false
	}
	for i, item := range items {
		if getId(item) == id {
			return item, i, true
		}
	}
	var zero T
	return zero, -1, false
}

// FindCategory locates a category by slug id.
func FindCategory(idx Index, id string) (Category, int, bool) {
	return findById(idx.Categories, strings.ToLower(strings.TrimSpace(id)), func(c Category) string { return c.Id })
}

// FindProduct locates a product by UUID id.
func FindProduct(idx Index, id string) (Product, int, bool) {
	return findById(idx.Products, strings.TrimSpace(id), func(p Product) string { return p.Id })
}

// FindTag locates a public tag by UUID id.
func FindTag(idx Index, id string) (Tag, int, bool) {
	return findById(idx.Tags, strings.TrimSpace(id), func(t Tag) string { return t.Id })
}

// NextReleaseId returns the next YYYY-MM-DD-NNN tag for now.UTC() after publishedTags.
func NextReleaseId(now time.Time, publishedTags []string) string {
	prefix := now.UTC().Format("2006-01-02") + "-"
	maxSeq := 0
	for _, tag := range publishedTags {
		suffix, ok := strings.CutPrefix(tag, prefix)
		if !ok || len(suffix) == 0 {
			continue
		}
		n, err := strconv.Atoi(suffix)
		if err == nil && n > maxSeq {
			maxSeq = n
		}
	}
	return fmt.Sprintf("%s%03d", prefix, maxSeq+1)
}

// CanonicalAssetName returns the GitHub-safe IPA asset name <bundleId>-<version>-<build>-<sha256[:8]>.ipa,
// omitting <build> when it is empty or matches <version>.
func CanonicalAssetName(bundleId, version, build, sha256Hex string) string {
	prefix := sha256Hex
	if len(prefix) > assetHashPrefixLen {
		prefix = prefix[:assetHashPrefixLen]
	}
	bundleSeg := sanitizeAssetSegment(bundleId)
	verSeg := sanitizeAssetSegment(version)
	hashSeg := sanitizeAssetSegment(prefix)
	if strings.TrimSpace(build) == "" {
		return fmt.Sprintf("%s-%s-%s.ipa", bundleSeg, verSeg, hashSeg)
	}
	buildSeg := sanitizeAssetSegment(build)
	if buildSeg == verSeg {
		return fmt.Sprintf("%s-%s-%s.ipa", bundleSeg, verSeg, hashSeg)
	}
	return fmt.Sprintf("%s-%s-%s-%s.ipa", bundleSeg, verSeg, buildSeg, hashSeg)
}

// RetagDraft updates idx.ReleaseId and draft version paths from oldReleaseId to newReleaseId.
func RetagDraft(idx *Index, oldReleaseId, newReleaseId string) {
	if idx == nil || newReleaseId == "" {
		return
	}
	idx.ReleaseId = newReleaseId
	if oldReleaseId == "" || oldReleaseId == newReleaseId {
		return
	}
	oldPrefix := oldReleaseId + "/"
	newPrefix := newReleaseId + "/"
	for i := range idx.Bundles {
		for j := range idx.Bundles[i].Versions {
			if rest, ok := strings.CutPrefix(idx.Bundles[i].Versions[j].File.Path, oldPrefix); ok {
				idx.Bundles[i].Versions[j].File.Path = newPrefix + rest
			}
		}
	}
}

// CheckDuplicate checks whether a candidate build collides with idx by cdHash or (bundleId, version, build).
func CheckDuplicate(idx Index, bundleId, version, build, cdHash string, allowSameVersion bool) error {
	for _, b := range idx.Bundles {
		for _, ver := range b.Versions {
			if ver.CdHash == cdHash {
				return &DuplicateError{
					Kind:     DuplicateCdHash,
					BundleId: b.Id,
					Existing: ver,
				}
			}
		}
	}
	if allowSameVersion {
		return nil
	}
	if b, _, found := FindBundle(idx, bundleId); found {
		for _, ver := range b.Versions {
			if ver.Version == version && ver.Build == build {
				return &DuplicateError{
					Kind:     DuplicateVersion,
					BundleId: bundleId,
					Existing: ver,
				}
			}
		}
	}
	return nil
}

// UpsertVersion inserts ver into idx and keeps bundle-level IPA metadata anchored to the newest version by release date.
func UpsertVersion(idx *Index, bundleMeta Bundle, ver Version) {
	if idx == nil {
		return
	}
	for i := range idx.Bundles {
		if idx.Bundles[i].Id != bundleMeta.Id {
			continue
		}
		b := &idx.Bundles[i]
		b.Versions = append(b.Versions, ver)
		slices.SortFunc(b.Versions, CompareVersionsNewestFirst)
		mergeBundleMetadata(b, bundleMeta, b.Versions[0].CdHash == ver.CdHash)
		Canonicalize(idx)
		return
	}
	bundleMeta.Versions = []Version{ver}
	idx.Bundles = append(idx.Bundles, bundleMeta)
	Canonicalize(idx)
}

// RemoveVersion removes the version identified by (bundleId, cdHash), prunes empty bundles,
// and refreshes bundle-level IPA metadata via metaLookup when the newest version is removed.
func RemoveVersion(idx *Index, bundleId, cdHash string, metaLookup func(Version) *Bundle) (removed Version, ok bool) {
	if idx == nil {
		return Version{}, false
	}
	for i := range idx.Bundles {
		if idx.Bundles[i].Id != bundleId {
			continue
		}
		b := &idx.Bundles[i]
		verIdx := -1
		for j, v := range b.Versions {
			if v.CdHash == cdHash {
				verIdx = j
				removed = v
				break
			}
		}
		if verIdx < 0 {
			return Version{}, false
		}
		b.Versions = slices.Delete(b.Versions, verIdx, verIdx+1)
		if len(b.Versions) == 0 {
			idx.Bundles = slices.Delete(idx.Bundles, i, i+1)
			return removed, true
		}
		if verIdx == 0 && metaLookup != nil {
			if nextMeta := metaLookup(b.Versions[0]); nextMeta != nil {
				mergeBundleMetadata(b, *nextMeta, true)
			}
		}
		return removed, true
	}
	return Version{}, false
}

// DeleteBundle removes the bundle identified by bundleId along with all of its versions.
func DeleteBundle(idx *Index, bundleId string) (Bundle, bool) {
	if idx == nil {
		return Bundle{}, false
	}
	for i := range idx.Bundles {
		if idx.Bundles[i].Id != bundleId {
			continue
		}
		removed := idx.Bundles[i]
		idx.Bundles = slices.Delete(idx.Bundles, i, i+1)
		return removed, true
	}
	return Bundle{}, false
}

// SaveCategory creates or updates a category keyed by slug id, renaming references across products and bundles when prevId changes,
// and optionally syncing attached product and bundle memberships when non-nil slices are provided.
func SaveCategory(idx *Index, prevId, id string, name LocalizedText, aliases, productIds, bundleIds []string) (Category, error) {
	if idx == nil {
		return Category{}, nil
	}
	prevId = strings.ToLower(strings.TrimSpace(prevId))
	id = strings.ToLower(strings.TrimSpace(id))
	normName := NormalizeLocalizedText(name)
	if !ValidCategoryId(id) {
		return Category{}, fmt.Errorf("%w: invalid category id %q", ErrInvalidCategory, id)
	}
	if err := ValidateLocalizedText(normName, "category "+id); err != nil {
		return Category{}, fmt.Errorf("%w: %w", ErrInvalidCategory, err)
	}
	primary := normName.Primary()

	targetIdx := -1
	if prevId != "" {
		_, pos, found := FindCategory(*idx, prevId)
		if !found {
			return Category{}, fmt.Errorf("%w: category %q", ErrNotFound, prevId)
		}
		targetIdx = pos
	}
	for i, existing := range idx.Categories {
		if i == targetIdx {
			continue
		}
		if existing.Id == id {
			return Category{}, fmt.Errorf("%w: category id %q already exists", ErrInvalidCategory, id)
		}
		if existing.Name.Primary() == primary {
			return Category{}, fmt.Errorf("%w: category %q already exists", ErrInvalidCategory, primary)
		}
	}

	var wantProducts, wantBundles map[string]bool
	var err error
	if productIds != nil {
		wantProducts, err = resolveProductIdSet(*idx, productIds)
		if err != nil {
			return Category{}, err
		}
	}
	if bundleIds != nil {
		wantBundles, err = resolveBundleIdSet(*idx, bundleIds)
		if err != nil {
			return Category{}, err
		}
	}

	if wantBundles != nil {
		var assignedConflicts []string
		for _, b := range idx.Bundles {
			if wantBundles[b.Id] && b.ProductId != "" && (prevId == "" || !slices.Contains(b.Categories, prevId)) {
				assignedConflicts = append(assignedConflicts, b.Id)
			}
		}
		if len(assignedConflicts) > 0 {
			return Category{}, &BundleAssignedError{BundleIds: assignedConflicts}
		}
	}
	if wantProducts != nil && prevId != "" {
		var blocked []string
		for _, p := range idx.Products {
			if slices.Contains(p.Categories, prevId) && !wantProducts[p.Id] && len(p.Categories) <= 1 {
				blocked = append(blocked, p.Id)
			}
		}
		if len(blocked) > 0 {
			return Category{}, &CategoryRequiredError{ProductIds: blocked}
		}
	}

	cat := Category{
		Id:      id,
		Name:    normName,
		Aliases: uniqueNonEmpty(aliases),
	}
	if targetIdx < 0 {
		idx.Categories = append(idx.Categories, cat)
	} else {
		idx.Categories[targetIdx] = cat
		if prevId != id {
			replaceCategoryRef(idx, prevId, id)
		}
	}
	if wantProducts != nil {
		for i := range idx.Products {
			p := &idx.Products[i]
			p.Categories = syncStringMembership(p.Categories, id, wantProducts[p.Id])
		}
	}
	if wantBundles != nil {
		for i := range idx.Bundles {
			b := &idx.Bundles[i]
			b.Categories = syncStringMembership(b.Categories, id, wantBundles[b.Id])
		}
	}

	Canonicalize(idx)
	saved, _, _ := FindCategory(*idx, id)
	return saved, nil
}

// DeleteCategory removes a category and strips its id from every product and bundle.
func DeleteCategory(idx *Index, id string) (Category, error) {
	if idx == nil {
		return Category{}, nil
	}
	id = strings.ToLower(strings.TrimSpace(id))
	removed, pos, found := FindCategory(*idx, id)
	if !found {
		return Category{}, fmt.Errorf("%w: category %q", ErrNotFound, id)
	}
	var blocked []string
	for _, p := range idx.Products {
		if slices.Contains(p.Categories, removed.Id) && len(p.Categories) <= 1 {
			blocked = append(blocked, p.Id)
		}
	}
	if len(blocked) > 0 {
		return Category{}, &CategoryRequiredError{ProductIds: blocked}
	}
	idx.Categories = slices.Delete(idx.Categories, pos, pos+1)
	for i := range idx.Products {
		idx.Products[i].Categories = removeExactString(idx.Products[i].Categories, removed.Id)
	}
	for i := range idx.Bundles {
		idx.Bundles[i].Categories = removeExactString(idx.Bundles[i].Categories, removed.Id)
	}
	Canonicalize(idx)
	return removed, nil
}

func replaceCategoryRef(idx *Index, oldId, newId string) {
	for i := range idx.Products {
		for j, cid := range idx.Products[i].Categories {
			if cid == oldId {
				idx.Products[i].Categories[j] = newId
			}
		}
	}
	for i := range idx.Bundles {
		for j, cid := range idx.Bundles[i].Categories {
			if cid == oldId {
				idx.Bundles[i].Categories[j] = newId
			}
		}
	}
}

// SaveTag creates or updates a public store tag and syncs its membership across idx.Products and idx.Bundles.
func SaveTag(idx *Index, id string, name LocalizedText, aliases []string, color TagColor, weight int, productIds, bundleIds []string) (Tag, error) {
	if idx == nil {
		return Tag{}, nil
	}
	id = strings.TrimSpace(id)
	normName := NormalizeLocalizedText(name)
	if err := ValidateLocalizedText(normName, "tag"); err != nil {
		return Tag{}, fmt.Errorf("%w: %w", ErrInvalidTag, err)
	}
	primary := normName.Primary()
	if !ValidTagColor(color) {
		return Tag{}, fmt.Errorf("%w: invalid tag color %q", ErrInvalidTag, color)
	}
	if color == "" {
		color = TagColorBlue
	}

	targetIdx := -1
	if id != "" {
		_, pos, found := FindTag(*idx, id)
		if !found {
			return Tag{}, fmt.Errorf("%w: tag %q", ErrNotFound, id)
		}
		targetIdx = pos
	}
	for i, existing := range idx.Tags {
		if i != targetIdx && existing.Name.Primary() == primary {
			return Tag{}, fmt.Errorf("%w: tag %q already exists", ErrInvalidTag, primary)
		}
	}

	wantProducts, err := resolveProductIdSet(*idx, productIds)
	if err != nil {
		return Tag{}, err
	}
	wantBundles, err := resolveBundleIdSet(*idx, bundleIds)
	if err != nil {
		return Tag{}, err
	}

	var savedId string
	if targetIdx < 0 {
		savedId = NewTagId()
		idx.Tags = append(idx.Tags, Tag{
			Id:      savedId,
			Name:    normName,
			Aliases: uniqueNonEmpty(aliases),
			Color:   color,
			Weight:  weight,
		})
	} else {
		tag := &idx.Tags[targetIdx]
		savedId = tag.Id
		tag.Name = normName
		tag.Aliases = uniqueNonEmpty(aliases)
		tag.Color = color
		tag.Weight = weight
	}

	for i := range idx.Products {
		p := &idx.Products[i]
		p.Tags = syncStringMembership(p.Tags, savedId, wantProducts[p.Id])
	}
	for i := range idx.Bundles {
		b := &idx.Bundles[i]
		b.Tags = syncStringMembership(b.Tags, savedId, wantBundles[b.Id])
	}

	Canonicalize(idx)
	saved, _, _ := FindTag(*idx, savedId)
	return saved, nil
}

// DeleteTag removes a public tag from idx.Tags and strips its id from every product and bundle.
func DeleteTag(idx *Index, id string) (Tag, error) {
	if idx == nil {
		return Tag{}, nil
	}
	id = strings.TrimSpace(id)
	removed, pos, found := FindTag(*idx, id)
	if !found {
		return Tag{}, fmt.Errorf("%w: tag %q", ErrNotFound, id)
	}
	idx.Tags = slices.Delete(idx.Tags, pos, pos+1)
	for i := range idx.Products {
		idx.Products[i].Tags = removeExactString(idx.Products[i].Tags, removed.Id)
	}
	for i := range idx.Bundles {
		idx.Bundles[i].Tags = removeExactString(idx.Bundles[i].Tags, removed.Id)
	}
	Canonicalize(idx)
	return removed, nil
}

// SaveProduct creates or updates a store product and syncs Bundle.ProductId membership across idx.Bundles.
func SaveProduct(idx *Index, id, name string, aliases []string, icon, country string, categoryIds, tagIds, bundleIds []string) (Product, error) {
	if idx == nil {
		return Product{}, nil
	}
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	icon = strings.TrimSpace(icon)
	country = NormalizeCountryCode(country)
	if icon != "" && !ValidIconName(icon) {
		return Product{}, fmt.Errorf("%w: invalid icon filename %q", ErrInvalidProduct, icon)
	}
	if country != "" && !ValidCountryCode(country) {
		return Product{}, fmt.Errorf("%w: invalid country code %q", ErrInvalidCountry, country)
	}
	cleanCats, cleanTags, err := validateRefSelection(*idx, categoryIds, tagIds)
	if err != nil {
		return Product{}, err
	}
	var missing []string
	if name == "" {
		missing = append(missing, "name")
	}
	if icon == "" {
		missing = append(missing, "icon")
	}
	if country == "" {
		missing = append(missing, "country")
	}
	if len(cleanCats) == 0 {
		missing = append(missing, "categories")
	}
	if len(missing) > 0 {
		return Product{}, &ProductValidationError{MissingFields: missing}
	}
	wantBundles, err := resolveBundleIdSet(*idx, bundleIds)
	if err != nil {
		return Product{}, err
	}

	targetIdx := -1
	if id != "" {
		_, pos, found := FindProduct(*idx, id)
		if !found {
			return Product{}, fmt.Errorf("%w: product %q", ErrNotFound, id)
		}
		targetIdx = pos
	}
	var assignedConflicts []string
	for _, b := range idx.Bundles {
		if wantBundles[b.Id] && b.ProductId != "" && b.ProductId != id {
			assignedConflicts = append(assignedConflicts, b.Id)
		}
	}
	if len(assignedConflicts) > 0 {
		return Product{}, &BundleAssignedError{BundleIds: assignedConflicts}
	}

	var savedId string
	if targetIdx < 0 {
		savedId = NewProductId()
		idx.Products = append(idx.Products, Product{
			Id:         savedId,
			Name:       name,
			Aliases:    uniqueNonEmpty(aliases),
			Icon:       icon,
			Country:    country,
			Categories: cleanCats,
			Tags:       cleanTags,
		})
	} else {
		p := &idx.Products[targetIdx]
		savedId = p.Id
		p.Name = name
		p.Aliases = uniqueNonEmpty(aliases)
		p.Icon = icon
		p.Country = country
		p.Categories = cleanCats
		p.Tags = cleanTags
	}

	for i := range idx.Bundles {
		b := &idx.Bundles[i]
		if wantBundles[b.Id] {
			b.ProductId = savedId
			b.Country = ""
			b.Categories = nil
			b.Aliases = nil
		} else if b.ProductId == savedId {
			b.ProductId = ""
		}
	}

	Canonicalize(idx)
	saved, _, _ := FindProduct(*idx, savedId)
	return saved, nil
}

// DeleteProduct removes a product and detaches any bundles previously linked to it.
func DeleteProduct(idx *Index, id string) (Product, error) {
	if idx == nil {
		return Product{}, nil
	}
	id = strings.TrimSpace(id)
	removed, pos, found := FindProduct(*idx, id)
	if !found {
		return Product{}, fmt.Errorf("%w: product %q", ErrNotFound, id)
	}
	idx.Products = slices.Delete(idx.Products, pos, pos+1)
	for i := range idx.Bundles {
		if idx.Bundles[i].ProductId == removed.Id {
			idx.Bundles[i].ProductId = ""
		}
	}
	Canonicalize(idx)
	return removed, nil
}

// UpdateBundleMeta updates a bundle's product link, manual display name, country, categories, tags, aliases, and description.
func UpdateBundleMeta(idx *Index, bundleId, productId, name, country string, categoryIds, tagIds, aliases []string, description LocalizedText) error {
	if idx == nil {
		return nil
	}
	_, pos, found := FindBundle(*idx, bundleId)
	if !found {
		return fmt.Errorf("%w: bundle %q", ErrNotFound, bundleId)
	}
	productId = strings.TrimSpace(productId)
	if productId != "" {
		if _, _, ok := FindProduct(*idx, productId); !ok {
			return fmt.Errorf("%w: %q", ErrInvalidProduct, productId)
		}
	}
	country = NormalizeCountryCode(country)
	if country != "" && !ValidCountryCode(country) {
		return fmt.Errorf("%w: %q", ErrInvalidCountry, country)
	}
	normDesc := NormalizeLocalizedMultilineText(description)
	if err := ValidateOptionalLocalizedMultilineText(normDesc, "bundle "+bundleId+" description"); err != nil {
		return err
	}
	var cleanCats, cleanTags []string
	var err error
	if productId != "" {
		_, cleanTags, err = validateRefSelection(*idx, nil, tagIds)
	} else {
		cleanCats, cleanTags, err = validateRefSelection(*idx, categoryIds, tagIds)
	}
	if err != nil {
		return err
	}
	b := &idx.Bundles[pos]
	if trimmedName := strings.TrimSpace(name); trimmedName != "" {
		b.Name = trimmedName
	}
	b.ProductId = productId
	b.Tags = cleanTags
	b.Description = normDesc
	if productId != "" {
		b.Country = ""
		b.Categories = nil
		b.Aliases = nil
	} else {
		b.Country = country
		b.Categories = cleanCats
		b.Aliases = uniqueNonEmpty(aliases)
	}
	Canonicalize(idx)
	return nil
}

func resolveIdSet[T any](items []T, ids []string, getId func(T) string, sentinel error) (map[string]bool, error) {
	existing := make(map[string]bool, len(items))
	for _, item := range items {
		existing[getId(item)] = true
	}
	want := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !existing[id] {
			return nil, fmt.Errorf("%w: %q", sentinel, id)
		}
		want[id] = true
	}
	return want, nil
}

func resolveProductIdSet(idx Index, ids []string) (map[string]bool, error) {
	return resolveIdSet(idx.Products, ids, func(p Product) string { return p.Id }, ErrInvalidProduct)
}

func resolveBundleIdSet(idx Index, ids []string) (map[string]bool, error) {
	return resolveIdSet(idx.Bundles, ids, func(b Bundle) string { return b.Id }, ErrNotFound)
}

func validateRefSelection(idx Index, categoryIds, tagIds []string) ([]string, []string, error) {
	catSet := make(map[string]bool, len(idx.Categories))
	for _, cat := range idx.Categories {
		catSet[cat.Id] = true
	}
	tagSet := make(map[string]bool, len(idx.Tags))
	for _, tag := range idx.Tags {
		tagSet[tag.Id] = true
	}
	cleanCats := uniqueNonEmpty(categoryIds)
	for _, cid := range cleanCats {
		if !catSet[cid] {
			return nil, nil, fmt.Errorf("%w: %q", ErrInvalidCategory, cid)
		}
	}
	cleanTags := uniqueNonEmpty(tagIds)
	for _, tid := range cleanTags {
		if !tagSet[tid] {
			return nil, nil, fmt.Errorf("%w: %q", ErrInvalidTag, tid)
		}
	}
	return cleanCats, cleanTags, nil
}

func syncStringMembership(list []string, target string, want bool) []string {
	has := slices.Contains(list, target)
	if want {
		if !has {
			return append(list, target)
		}
		return list
	}
	if has {
		return removeExactString(list, target)
	}
	return list
}

// FormatChecksums formats standard SHA256SUMS lines sorted by filename.
func FormatChecksums(entries map[string]string) []byte {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)

	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "%s  %s\n", entries[name], name)
	}
	return []byte(b.String())
}

// StampPublishedAt sets PublishedAt on every version whose PublishedAt is currently empty,
// returning how many versions were updated.
func StampPublishedAt(idx *Index, publishedAt string) int {
	if idx == nil || publishedAt == "" {
		return 0
	}
	stamped := 0
	for i := range idx.Bundles {
		for j := range idx.Bundles[i].Versions {
			if idx.Bundles[i].Versions[j].PublishedAt == "" {
				idx.Bundles[i].Versions[j].PublishedAt = publishedAt
				stamped++
			}
		}
	}
	return stamped
}

func mergeBundleMetadata(dst *Bundle, src Bundle, preferSrc bool) {
	if preferSrc {
		if src.Name != "" {
			dst.Name = src.Name
		}
		if src.AppStoreId > 0 {
			dst.AppStoreId = src.AppStoreId
		}
		if src.DeveloperName != "" {
			dst.DeveloperName = src.DeveloperName
		}
		if src.DeveloperId > 0 {
			dst.DeveloperId = src.DeveloperId
		}
		if src.Icon != "" {
			dst.Icon = src.Icon
		}
		return
	}
	if dst.Name == "" && src.Name != "" {
		dst.Name = src.Name
	}
	if dst.AppStoreId == 0 && src.AppStoreId > 0 {
		dst.AppStoreId = src.AppStoreId
	}
	if dst.DeveloperName == "" && src.DeveloperName != "" {
		dst.DeveloperName = src.DeveloperName
	}
	if dst.DeveloperId == 0 && src.DeveloperId > 0 {
		dst.DeveloperId = src.DeveloperId
	}
	if dst.Icon == "" && src.Icon != "" {
		dst.Icon = src.Icon
	}
}

func removeExactString(items []string, target string) []string {
	var kept []string
	for _, item := range items {
		if item != target {
			kept = append(kept, item)
		}
	}
	return kept
}

func sanitizeAssetSegment(s string) string {
	var b strings.Builder
	prevDot := false
	for i := range len(s) {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if ok {
			b.WriteByte(c)
			prevDot = false
			continue
		}
		if !prevDot {
			b.WriteByte('.')
			prevDot = true
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "unknown"
	}
	return out
}

func uniqueNonEmpty(items []string) []string {
	return appendUniqueStrings(nil, items)
}

func appendUniqueStrings(dst []string, items []string) []string {
	seen := make(map[string]bool, len(dst)+len(items))
	for _, item := range dst {
		seen[item] = true
	}
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		dst = append(dst, trimmed)
	}
	return dst
}
