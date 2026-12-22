package storeindex

import (
	"fmt"
	"slices"
	"strings"
)

// FormatReleaseNotes formats concise technical English release notes for a draft or published release.
func FormatReleaseNotes(idx Index, latest *Index, diff ReleaseDiff) string {
	totalVersions := 0
	productById := make(map[string]Product, len(idx.Products))
	if latest != nil {
		for _, prod := range latest.Products {
			productById[prod.Id] = prod
		}
	}
	for _, prod := range idx.Products {
		productById[prod.Id] = prod
	}

	labelsByBundle := make(map[string]string, len(idx.Bundles))
	activeBundles := make(map[string]bool, len(idx.Bundles))
	for _, b := range idx.Bundles {
		totalVersions += len(b.Versions)
		activeBundles[b.Id] = true
		if label := formatBundleContextLabel(b, productById); label != "" {
			labelsByBundle[b.Id] = label
		}
	}
	if latest != nil {
		for _, b := range latest.Bundles {
			if activeBundles[b.Id] {
				continue
			}
			if label := formatBundleContextLabel(b, productById); label != "" {
				labelsByBundle[b.Id] = label
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Release `%s` — %s (%s total).\n",
		idx.ReleaseId,
		pluralCount(len(idx.Bundles), "bundle", "bundles"),
		pluralCount(totalVersions, "version", "versions"),
	)
	if len(diff.Added) > 0 {
		lines := formatReleaseSectionLines(diff.Added, labelsByBundle)
		fmt.Fprintf(&b, "\n### Bundles added — %s (%s)\n",
			pluralCount(len(lines), "bundle", "bundles"),
			pluralCount(len(diff.Added), "version", "versions"),
		)
		for _, line := range lines {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	if len(diff.BundlesUpdated) > 0 {
		bundles := uniqueSortedStrings(diff.BundlesUpdated)
		sortBundlesByLabel(bundles, labelsByBundle)
		fmt.Fprintf(&b, "\n### Bundles updated — %s\n", pluralCount(len(bundles), "bundle", "bundles"))
		for _, bundleId := range bundles {
			if label := labelsByBundle[bundleId]; label != "" {
				fmt.Fprintf(&b, "- \\[%s]: `%s`\n", label, bundleId)
			} else {
				fmt.Fprintf(&b, "- `%s`\n", bundleId)
			}
		}
	}
	if len(diff.Removed) > 0 {
		lines := formatReleaseSectionLines(diff.Removed, labelsByBundle)
		fmt.Fprintf(&b, "\n### Bundles removed — %s (%s)\n",
			pluralCount(len(lines), "bundle", "bundles"),
			pluralCount(len(diff.Removed), "version", "versions"),
		)
		for _, line := range lines {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	writeReleaseListSection(&b, "Products added", "product", "products", diff.ProductsAdded)
	writeReleaseListSection(&b, "Products updated", "product", "products", diff.ProductsUpdated)
	writeReleaseListSection(&b, "Products removed", "product", "products", diff.ProductsRemoved)
	writeReleaseListSection(&b, "Categories added", "category", "categories", diff.CategoriesAdded)
	writeReleaseListSection(&b, "Categories updated", "category", "categories", diff.CategoriesUpdated)
	writeReleaseListSection(&b, "Categories removed", "category", "categories", diff.CategoriesRemoved)
	writeReleaseListSection(&b, "Tags added", "tag", "tags", diff.TagsAdded)
	writeReleaseListSection(&b, "Tags updated", "tag", "tags", diff.TagsUpdated)
	writeReleaseListSection(&b, "Tags removed", "tag", "tags", diff.TagsRemoved)
	return b.String()
}

func formatBundleContextLabel(b Bundle, productById map[string]Product) string {
	if prod, ok := productById[b.ProductId]; ok {
		return prod.Name
	}
	return ""
}

func sortBundlesByLabel(bundleIds []string, labelsByBundle map[string]string) {
	slices.SortFunc(bundleIds, func(a, b string) int {
		la, lb := labelsByBundle[a], labelsByBundle[b]
		if (la == "") != (lb == "") {
			if la != "" {
				return -1
			}
			return 1
		}
		if c := compareStringsFold(la, lb); c != 0 {
			return c
		}
		return compareStringsFold(a, b)
	})
}

func uniqueSortedStrings(values []string) []string {
	out := slices.Clone(values)
	slices.SortFunc(out, compareStringsFold)
	return slices.Compact(out)
}

func writeReleaseListSection(b *strings.Builder, heading, singular, plural string, names []string) {
	if len(names) == 0 {
		return
	}
	items := uniqueSortedStrings(names)
	fmt.Fprintf(b, "\n### %s — %s\n", heading, pluralCount(len(items), singular, plural))
	for _, name := range items {
		fmt.Fprintf(b, "- %s\n", name)
	}
}

func pluralCount(count int, singular, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", count, plural)
}

func formatReleaseSectionLines(refs []VersionRef, labelsByBundle map[string]string) []string {
	byBundle := make(map[string][]VersionRef)
	bundleIds := make([]string, 0)
	for _, ref := range refs {
		if _, exists := byBundle[ref.BundleId]; !exists {
			bundleIds = append(bundleIds, ref.BundleId)
		}
		byBundle[ref.BundleId] = append(byBundle[ref.BundleId], ref)
	}
	sortBundlesByLabel(bundleIds, labelsByBundle)

	lines := make([]string, 0, len(bundleIds))
	for _, bundleId := range bundleIds {
		vers := slices.Clone(byBundle[bundleId])
		slices.SortFunc(vers, func(a, b VersionRef) int {
			if cmp := compareNatural(a.Version, b.Version); cmp != 0 {
				return cmp
			}
			return compareNatural(a.Build, b.Build)
		})
		parts := make([]string, len(vers))
		for i, ref := range vers {
			parts[i] = formatVersionTag(ref)
		}
		joined := strings.Join(parts, "; ")
		if label := labelsByBundle[bundleId]; label != "" {
			lines = append(lines, fmt.Sprintf("\\[%s]: `%s` %s", label, bundleId, joined))
		} else {
			lines = append(lines, fmt.Sprintf("`%s` %s", bundleId, joined))
		}
	}
	return lines
}

func formatVersionTag(ref VersionRef) string {
	ver := ref.Version
	if ver != "" && !strings.HasPrefix(ver, "v") && !strings.HasPrefix(ver, "V") {
		ver = "v" + ver
	}
	if ref.Build != "" && ref.Build != ref.Version {
		return fmt.Sprintf("%s (`%s`)", ver, ref.Build)
	}
	return ver
}

func compareStringsFold(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
