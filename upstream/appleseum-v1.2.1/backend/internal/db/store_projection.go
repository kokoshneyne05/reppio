package db

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"appleseum/backend/internal/searchnorm"
)

// StoreBundleProjection is the SQLite search/grouping projection of one store bundle from a cached index.
type StoreBundleProjection struct {
	BundleId      string
	ProductId     string
	DisplayName   string
	SearchNorm    string
	SearchCompact string
}

// SetDefaultStore configures the fallback store ID used when a package's original source_store is inactive.
func (d *Db) SetDefaultStore(id string) {
	d.defStoreMu.Lock()
	d.defStore = id
	d.defStoreMu.Unlock()
}

func (d *Db) fallbackStore() string {
	d.defStoreMu.RLock()
	id := d.defStore
	d.defStoreMu.RUnlock()
	return id
}

// ReplaceStoreProjection replaces the cached bundle projection for storeId atomically.
func (d *Db) ReplaceStoreProjection(ctx context.Context, storeId string, rows []StoreBundleProjection) error {
	if storeId == "" {
		return nil
	}
	return d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM store_index_bundles WHERE store_id=?", storeId); err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO store_index_bundles(store_id,bundle_id,product_id,display_name,search_norm,search_compact)
 VALUES(?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			if r.BundleId == "" {
				continue
			}
			if _, err := stmt.ExecContext(ctx, storeId, r.BundleId, r.ProductId, r.DisplayName, r.SearchNorm, r.SearchCompact); err != nil {
				return err
			}
		}
		return nil
	})
}

// PruneStoreProjections removes projections for stores no longer configured in the current process.
func (d *Db) PruneStoreProjections(ctx context.Context, activeStoreIds []string) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if len(activeStoreIds) == 0 {
			_, err := tx.ExecContext(ctx, "DELETE FROM store_index_bundles")
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM store_index_bundles WHERE store_id NOT IN (SELECT value FROM json_each(?))", jsonArray[string](activeStoreIds))
		return err
	})
}

func prefixAlias(alias string) string {
	if alias == "" {
		return ""
	}
	return alias + "."
}

func storeBundleSubquery(alias, tableAlias, selectExpr, def string) (string, []any) {
	p := prefixAlias(alias)
	sub := "(SELECT " + selectExpr + " FROM store_index_bundles " + tableAlias +
		" WHERE " + tableAlias + ".bundle_id=" + p + "bundle" +
		" AND (" + tableAlias + ".store_id=" + p + "source_store OR (? != '' AND " + tableAlias + ".store_id=?))" +
		" ORDER BY CASE WHEN " + tableAlias + ".store_id=" + p + "source_store THEN 0 ELSE 1 END LIMIT 1)"
	return sub, []any{def, def}
}

func (d *Db) storeProductIdExpr(alias string) (string, []any) {
	p := prefixAlias(alias)
	sub, args := storeBundleSubquery(alias, "sb", "sb.product_id", d.fallbackStore())
	expr := "CASE WHEN " + p + "source='store' AND " + p + "bundle!='' THEN COALESCE(" + sub + ",'') ELSE '' END"
	return expr, args
}

// packageDisplayNameExpr resolves the display name for a package: store product name
// for Store apps when available, or user-defined custom_name from bundle_meta otherwise.
func (d *Db) packageDisplayNameExpr(alias string) (string, []any) {
	p := prefixAlias(alias)
	sub, args := storeBundleSubquery(alias, "sb", "CASE WHEN sb.product_id!='' AND sb.display_name!='' THEN sb.display_name ELSE "+p+"name END", d.fallbackStore())
	custom := bundleCustomNameSubquery(p + "bundle")
	expr := "CASE WHEN " + p + "source='store' AND " + p + "bundle!='' THEN COALESCE(" + sub + "," + p + "name) WHEN " + p + "bundle!='' THEN COALESCE(NULLIF(" + custom + ",'')," + p + "name) ELSE " + p + "name END"
	return expr, args
}

func (d *Db) groupKeyExpr(alias string) (string, []any) {
	prodExpr, args := d.storeProductIdExpr(alias)
	return d.groupKeyFromProductExpr(alias, prodExpr), args
}

func (d *Db) groupKeyFromProductExpr(alias, prodExpr string) string {
	p := prefixAlias(alias)
	prodRef := "NULLIF((" + prodExpr + "),'')"
	return "COALESCE('sp:'||" + prodRef + ", CASE WHEN " + p + "bundle!='' THEN 'b:'||" + p + "bundle WHEN " + p + "app_id>0 THEN 'a:'||" + p + "app_id ELSE 'p:'||" + p + "id END)"
}

func appendBundleMatchForm(tableAlias string, conds []string, args []any, words []string, compact string) ([]string, []any) {
	if len(words) > 0 {
		wordConds := make([]string, len(words))
		for i, w := range words {
			wordConds[i] = "instr(" + tableAlias + ".search_norm, ?) > 0"
			args = append(args, w)
		}
		conds = append(conds, "("+strings.Join(wordConds, " AND ")+")")
	}
	if compact != "" {
		conds = append(conds, "instr("+tableAlias+".search_compact, ?) > 0")
		args = append(args, compact)
	}
	return conds, args
}

func searchMatchClauses(tableAlias string, q searchnorm.Query) ([]string, []any) {
	if q.Norm == "" {
		return nil, nil
	}
	conds, args := appendBundleMatchForm(tableAlias, nil, nil, q.Words, q.Compact)
	if q.Translit != "" && (q.Translit != q.Norm || q.TranslitCompact != q.Compact) {
		conds, args = appendBundleMatchForm(tableAlias, conds, args, q.TranslitWords, q.TranslitCompact)
	}
	return conds, args
}

func storeBundleMatchPredicate(alias string, q searchnorm.Query, defStore string) (string, []any) {
	conds, args := searchMatchClauses("sb", q)
	if len(conds) == 0 {
		return "0", nil
	}
	p := prefixAlias(alias)
	sub, subArgs := storeBundleSubquery(alias, "sb2", "sb2.store_id", defStore)
	pred := "(" + p + "source='store' AND " + p + "bundle!='' AND EXISTS(" +
		"SELECT 1 FROM store_index_bundles sb" +
		" WHERE sb.bundle_id=" + p + "bundle AND sb.store_id=COALESCE(" + sub + ",'') AND (" + strings.Join(conds, " OR ") + ")" +
		"))"
	return pred, slices.Concat(subArgs, args)
}

func (d *Db) extraPackageSearchPredicates(alias, query string) ([]string, []any) {
	q := searchnorm.PrepareQuery(query)
	var conds []string
	var args []any
	if storePred, storeArgs := storeBundleMatchPredicate(alias, q, d.fallbackStore()); storePred != "0" {
		conds = append(conds, storePred)
		args = append(args, storeArgs...)
	}
	if metaPred, metaArgs := bundleMetaMatchPredicate(alias, q); metaPred != "0" {
		conds = append(conds, metaPred)
		args = append(args, metaArgs...)
	}
	return conds, args
}

func (d *Db) librarySearchFilter(where string, args []any, query string) (string, []any) {
	if query == "" {
		return where, args
	}
	ids, ftsArgs := searchIds(packageSearch, query)
	conds := []string{"id IN (" + ids + ")"}
	extraConds, extraArgs := d.extraPackageSearchPredicates("", query)
	conds = append(conds, extraConds...)
	allArgs := slices.Concat(args, ftsArgs, extraArgs)
	if len(conds) == 1 {
		return where + " AND " + conds[0], allArgs
	}
	return where + " AND (" + strings.Join(conds, " OR ") + ")", allArgs
}
