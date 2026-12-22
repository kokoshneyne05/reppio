package storeindex

import (
	"slices"
	"strings"
)

// ComputeDiff computes the release diff between the last published release index (nil on initial release) and active.
func ComputeDiff(latest *Index, active Index) ReleaseDiff {
	var diff ReleaseDiff
	if latest == nil {
		for _, b := range active.Bundles {
			for _, ver := range b.Versions {
				diff.Added = append(diff.Added, VersionRef{
					BundleId: b.Id,
					Version:  ver.Version,
					Build:    ver.Build,
				})
			}
		}
		for _, cat := range active.Categories {
			diff.CategoriesAdded = append(diff.CategoriesAdded, cat.Name.Primary())
		}
		for _, prod := range active.Products {
			diff.ProductsAdded = append(diff.ProductsAdded, prod.Name)
		}
		for _, tag := range active.Tags {
			diff.TagsAdded = append(diff.TagsAdded, tag.Name.Primary())
		}
		return diff
	}

	catRenames := detectCategoryRenames(latest, active)
	latestVersions := make(map[string]bool)
	latestBundles := make(map[string]Bundle, len(latest.Bundles))
	for _, b := range latest.Bundles {
		latestBundles[b.Id] = b
		for _, ver := range b.Versions {
			latestVersions[b.Id+":"+ver.CdHash] = true
		}
	}

	activeVersions := make(map[string]bool)
	for _, b := range active.Bundles {
		for _, ver := range b.Versions {
			key := b.Id + ":" + ver.CdHash
			activeVersions[key] = true
			if !latestVersions[key] {
				diff.Added = append(diff.Added, VersionRef{
					BundleId: b.Id,
					Version:  ver.Version,
					Build:    ver.Build,
				})
			}
		}
		if prev, exists := latestBundles[b.Id]; exists && bundleMetaChanged(prev, b, catRenames) {
			diff.BundlesUpdated = append(diff.BundlesUpdated, b.Id)
		}
	}

	for _, b := range latest.Bundles {
		for _, ver := range b.Versions {
			if !activeVersions[b.Id+":"+ver.CdHash] {
				diff.Removed = append(diff.Removed, VersionRef{
					BundleId: b.Id,
					Version:  ver.Version,
					Build:    ver.Build,
				})
			}
		}
	}

	diff.CategoriesAdded, diff.CategoriesUpdated, diff.CategoriesRemoved = diffCategoriesWithRenames(
		latest.Categories,
		active.Categories,
		catRenames,
		func(c Category) string { return c.Name.Primary() },
	)
	diff.ProductsAdded, diff.ProductsUpdated, diff.ProductsRemoved = diffNamedEntities(
		latest.Products,
		active.Products,
		func(p Product) string { return p.Id },
		func(p Product) string { return p.Name },
		func(a, b Product) bool { return productMetaChanged(a, b, catRenames) },
	)
	diff.TagsAdded, diff.TagsUpdated, diff.TagsRemoved = diffNamedEntities(
		latest.Tags,
		active.Tags,
		func(t Tag) string { return t.Id },
		func(t Tag) string { return t.Name.Primary() },
		tagMetaChanged,
	)
	return diff
}

// ComputeEntityChanges reports added and updated entity IDs between latest (nil if unpublished) and active.
func ComputeEntityChanges(latest *Index, active Index) EntityChanges {
	var out EntityChanges
	if latest == nil {
		for _, b := range active.Bundles {
			out.BundlesAdded = append(out.BundlesAdded, b.Id)
		}
		for _, p := range active.Products {
			out.ProductsAdded = append(out.ProductsAdded, p.Id)
		}
		for _, c := range active.Categories {
			out.CategoriesAdded = append(out.CategoriesAdded, c.Id)
		}
		for _, t := range active.Tags {
			out.TagsAdded = append(out.TagsAdded, t.Id)
		}
		return out
	}
	catRenames := detectCategoryRenames(latest, active)
	out.BundlesAdded, out.BundlesUpdated, _ = diffNamedEntities(
		latest.Bundles,
		active.Bundles,
		func(b Bundle) string { return b.Id },
		func(b Bundle) string { return b.Id },
		func(a, b Bundle) bool { return bundleEntityChanged(a, b, catRenames) },
	)
	out.ProductsAdded, out.ProductsUpdated, _ = diffNamedEntities(
		latest.Products,
		active.Products,
		func(p Product) string { return p.Id },
		func(p Product) string { return p.Id },
		func(a, b Product) bool { return productMetaChanged(a, b, catRenames) },
	)
	out.CategoriesAdded, out.CategoriesUpdated, _ = diffCategoriesWithRenames(
		latest.Categories,
		active.Categories,
		catRenames,
		func(c Category) string { return c.Id },
	)
	out.TagsAdded, out.TagsUpdated, _ = diffNamedEntities(
		latest.Tags,
		active.Tags,
		func(t Tag) string { return t.Id },
		func(t Tag) string { return t.Id },
		tagMetaChanged,
	)
	return out
}

func categoryMetaChanged(a, b Category) bool {
	return !a.Name.Equal(b.Name) || !slices.Equal(a.Aliases, b.Aliases)
}

func tagMetaChanged(a, b Tag) bool {
	return !a.Name.Equal(b.Name) || a.Color != b.Color || a.Weight != b.Weight || !slices.Equal(a.Aliases, b.Aliases)
}

func bundleEntityChanged(a, b Bundle, catRenames map[string]string) bool {
	return bundleMetaChanged(a, b, catRenames) || !slices.EqualFunc(a.Versions, b.Versions, func(va, vb Version) bool {
		return va.CdHash == vb.CdHash
	})
}

func bundleMetaChanged(a, b Bundle, catRenames map[string]string) bool {
	return a.ProductId != b.ProductId ||
		a.Name != b.Name ||
		a.Country != b.Country ||
		!a.Description.Equal(b.Description) ||
		!sameCategoryRefs(a.Categories, b.Categories, catRenames) ||
		!slices.Equal(a.Tags, b.Tags) ||
		!slices.Equal(a.Aliases, b.Aliases)
}

func productMetaChanged(a, b Product, catRenames map[string]string) bool {
	return a.Name != b.Name ||
		a.Icon != b.Icon ||
		a.Country != b.Country ||
		!sameCategoryRefs(a.Categories, b.Categories, catRenames) ||
		!slices.Equal(a.Tags, b.Tags) ||
		!slices.Equal(a.Aliases, b.Aliases)
}

func sameCategoryRefs(prev, next []string, renames map[string]string) bool {
	if len(renames) == 0 {
		return slices.Equal(prev, next)
	}
	return slices.Equal(normalizeCategoryIds(prev, renames), normalizeCategoryIds(next, nil))
}

func normalizeCategoryIds(ids []string, renames map[string]string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, len(ids))
	for i, cid := range ids {
		if renamed := renames[cid]; renamed != "" {
			out[i] = renamed
		} else {
			out[i] = cid
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func detectCategoryRenames(latest *Index, active Index) map[string]string {
	if latest == nil {
		return nil
	}
	prevSet := make(map[string]bool, len(latest.Categories))
	for _, c := range latest.Categories {
		prevSet[c.Id] = true
	}
	nextSet := make(map[string]bool, len(active.Categories))
	for _, c := range active.Categories {
		nextSet[c.Id] = true
	}
	var removed, added []Category
	for _, c := range latest.Categories {
		if !nextSet[c.Id] {
			removed = append(removed, c)
		}
	}
	for _, c := range active.Categories {
		if !prevSet[c.Id] {
			added = append(added, c)
		}
	}
	if len(removed) == 0 || len(added) == 0 {
		return nil
	}

	oldMembers := categoryMemberSets(*latest)
	newMembers := categoryMemberSets(active)
	renames := make(map[string]string)
	matchedRemoved := make(map[string]bool)
	matchedAdded := make(map[string]bool)

	matchUniqueCategoryPairs(removed, added, matchedRemoved, matchedAdded, renames, func(r, a Category) bool {
		return r.Name.Equal(a.Name)
	})
	matchUniqueCategoryPairs(removed, added, matchedRemoved, matchedAdded, renames, func(r, a Category) bool {
		return len(oldMembers[r.Id]) > 0 && sameMemberSet(oldMembers[r.Id], newMembers[a.Id])
	})
	matchUniqueCategoryPairs(removed, added, matchedRemoved, matchedAdded, renames, func(r, a Category) bool {
		rp := r.Name.Primary()
		return rp != "" && strings.EqualFold(rp, a.Name.Primary())
	})
	if len(renames) == 0 {
		return nil
	}
	return renames
}

func matchUniqueCategoryPairs(
	removed, added []Category,
	matchedRemoved, matchedAdded map[string]bool,
	renames map[string]string,
	pred func(r, a Category) bool,
) {
	byRemoved := make(map[string][]string)
	byAdded := make(map[string][]string)
	for _, r := range removed {
		if matchedRemoved[r.Id] {
			continue
		}
		for _, a := range added {
			if matchedAdded[a.Id] || !pred(r, a) {
				continue
			}
			byRemoved[r.Id] = append(byRemoved[r.Id], a.Id)
			byAdded[a.Id] = append(byAdded[a.Id], r.Id)
		}
	}
	for rId, aIds := range byRemoved {
		if len(aIds) != 1 {
			continue
		}
		aId := aIds[0]
		if len(byAdded[aId]) == 1 {
			renames[rId] = aId
			matchedRemoved[rId] = true
			matchedAdded[aId] = true
		}
	}
}

func categoryMemberSets(idx Index) map[string]map[string]struct{} {
	out := make(map[string]map[string]struct{})
	addMember := func(cid, member string) {
		m := out[cid]
		if m == nil {
			m = make(map[string]struct{})
			out[cid] = m
		}
		m[member] = struct{}{}
	}
	for _, p := range idx.Products {
		for _, cid := range p.Categories {
			addMember(cid, "p:"+p.Id)
		}
	}
	for _, b := range idx.Bundles {
		for _, cid := range b.Categories {
			addMember(cid, "b:"+b.Id)
		}
	}
	return out
}

func sameMemberSet(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

func diffCategoriesWithRenames(
	prevList, nextList []Category,
	renames map[string]string,
	getValue func(Category) string,
) (added, updated, removed []string) {
	if len(renames) == 0 {
		return diffNamedEntities(
			prevList,
			nextList,
			func(c Category) string { return c.Id },
			getValue,
			categoryMetaChanged,
		)
	}
	prevMap := make(map[string]Category, len(prevList))
	for _, item := range prevList {
		prevMap[item.Id] = item
	}
	renamedByNewId := make(map[string]bool, len(renames))
	for _, newId := range renames {
		renamedByNewId[newId] = true
	}
	activeIds := make(map[string]bool, len(nextList))
	for _, item := range nextList {
		activeIds[item.Id] = true
		if renamedByNewId[item.Id] {
			updated = append(updated, getValue(item))
			continue
		}
		prev, exists := prevMap[item.Id]
		if !exists {
			added = append(added, getValue(item))
		} else if categoryMetaChanged(prev, item) {
			updated = append(updated, getValue(item))
		}
	}
	for _, item := range prevList {
		if !activeIds[item.Id] && renames[item.Id] == "" {
			removed = append(removed, getValue(item))
		}
	}
	return added, updated, removed
}

func diffNamedEntities[T any](
	prevList, nextList []T,
	getId func(T) string,
	getName func(T) string,
	changed func(T, T) bool,
) (added, updated, removed []string) {
	prevMap := make(map[string]T, len(prevList))
	for _, item := range prevList {
		prevMap[getId(item)] = item
	}
	activeIds := make(map[string]bool, len(nextList))
	for _, item := range nextList {
		id := getId(item)
		activeIds[id] = true
		prev, exists := prevMap[id]
		if !exists {
			added = append(added, getName(item))
		} else if changed(prev, item) {
			updated = append(updated, getName(item))
		}
	}
	for _, item := range prevList {
		if !activeIds[getId(item)] {
			removed = append(removed, getName(item))
		}
	}
	return added, updated, removed
}
