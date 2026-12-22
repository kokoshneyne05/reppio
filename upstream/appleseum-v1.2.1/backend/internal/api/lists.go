package api

import (
	"net/url"
	"slices"
	"strings"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/paging"
	"appleseum/backend/internal/wire"
)

const (
	defPageLimit         = 25
	maxQueryFilterValues = 64
)

// The newest rows come first unless the list is asked for by name.
var defSorts = map[wire.Table]string{wire.CatalogTable: "purchasedAt", wire.SharesTable: "createdAt"}

func oneOf(value string, allowed ...string) bool { return slices.Contains(allowed, value) }

// listQuery reads the paging, sorting, search and filter parameters of a list using the server's page-size ceiling.
func (a *Server) listQuery(q url.Values, table wire.Table) (db.Query, error) {
	return listQuery(q, table, wire.MaxPageSizeFor(a.cfg.Public))
}

// listQuery reads the paging, sorting, search and filter parameters of a list.
// It accepts only known parameters, each once; db checks the sort key itself.
func listQuery(q url.Values, table wire.Table, maxLimit int) (db.Query, error) {
	for key, values := range q {
		if table == wire.StoreTable && oneOf(key, "store", "countries", "categories", "tags") && len(values) == 1 {
			continue
		}
		if !oneOf(key, "limit", "cursor", "move", "sort", "direction", "q", "delisted", "mine") || len(values) != 1 {
			return db.Query{}, fault.InvalidRequest
		}
	}
	direction, delisted, mine := q.Get("direction"), q.Get("delisted"), q.Get("mine")
	_, filtersMine := q["mine"]
	if !oneOf(direction, "", "asc", "desc") || !oneOf(delisted, "", "true", "false") || !wire.Search(q.Get("q")) ||
		filtersMine && (table != wire.LibraryTable || !oneOf(mine, "true", "false")) {
		return db.Query{}, fault.InvalidRequest
	}
	query := db.Query{Sort: q.Get("sort"), Desc: direction == "desc", Search: q.Get("q"), Delisted: delisted == "true", Mine: mine != "false"}
	if table == wire.StoreTable {
		var err error
		if query.Countries, err = parseFilterCsv(q.Get("countries"), func(v string) bool { return v == "none" || wire.ValidCountryCode(v) }); err != nil {
			return db.Query{}, err
		}
		if query.Categories, err = parseFilterCsv(q.Get("categories"), wire.ValidCategoryId); err != nil {
			return db.Query{}, err
		}
		if query.Tags, err = parseFilterCsv(q.Get("tags"), wire.ValidTagId); err != nil {
			return db.Query{}, err
		}
	}
	if query.Sort == "" {
		if sort, newestFirst := defSorts[table]; newestFirst {
			query.Sort, query.Desc = sort, direction != "asc"
		} else if table == wire.StoreTable {
			query.Sort = "popularity"
		} else {
			query.Sort = "name"
		}
	}
	var err error
	query.Page, err = paging.ParsePage(q.Get("limit"), q.Get("cursor"), q.Get("move"), defPageLimit, maxLimit)
	return query, err
}

func parseFilterCsv(raw string, valid func(string) bool) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > maxQueryFilterValues {
		return nil, fault.InvalidRequest
	}
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		v := strings.TrimSpace(part)
		if !valid(v) {
			return nil, fault.InvalidRequest
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out, nil
}
