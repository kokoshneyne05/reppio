package db

import (
	"slices"
	"strings"
	"unicode/utf8"

	"appleseum/backend/internal/searchnorm"
)

const (
	catalogSearch searchSource = "catalog"
	packageSearch searchSource = "packages"
	shareSearch   searchSource = "shares"
)

type searchSource string

func fold(value string) string { return searchnorm.Normalize(value) }

func ftsQuote(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// Queries of three or more runes use the trigram index over normalized & compact forms;
// two-rune word queries use the unicode61 prefix index.
func searchIds(source searchSource, query string) (string, []any) {
	q := searchnorm.PrepareQuery(query)
	if q.Norm == "" {
		return "SELECT d.entity_id FROM search_documents d WHERE 0 AND d.source=?", []any{source}
	}
	if len(q.Words) == 1 && utf8.RuneCountInString(q.Norm) == 2 {
		return `SELECT d.entity_id FROM search_words
 CROSS JOIN search_documents d ON d.id=search_words.rowid WHERE d.source=? AND search_words MATCH ?`, []any{source, ftsQuote(q.Norm) + `*`}
	}
	var matchExpr string
	if len(q.Words) > 1 && !slices.ContainsFunc(q.Words, func(w string) bool { return utf8.RuneCountInString(w) < 3 }) {
		parts := make([]string, len(q.Words))
		for i, w := range q.Words {
			parts[i] = "name : " + ftsQuote(w)
		}
		matchExpr = "(" + strings.Join(parts, " AND ") + ")"
		if utf8.RuneCountInString(q.Compact) >= 3 {
			matchExpr += " OR compact : " + ftsQuote(q.Compact)
		}
	} else if utf8.RuneCountInString(q.Compact) >= 3 && q.Compact != q.Norm {
		matchExpr = "name : " + ftsQuote(q.Norm) + " OR compact : " + ftsQuote(q.Compact)
	} else {
		matchExpr = ftsQuote(q.Norm)
	}
	// CROSS JOIN keeps FTS hits ahead of metadata lookups by primary key.
	return `SELECT d.entity_id FROM search_names
 CROSS JOIN search_documents d ON d.id=search_names.rowid WHERE d.source=? AND search_names MATCH ?`, []any{source, matchExpr}
}

func searchFilter(source searchSource, where string, args []any, query string) (string, []any) {
	if query == "" {
		return where, args
	}
	ids, values := searchIds(source, query)
	return where + " AND id IN (" + ids + ")", append(args, values...)
}
