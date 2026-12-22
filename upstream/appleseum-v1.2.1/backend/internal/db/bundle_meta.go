package db

import (
	"context"
	"strings"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/searchnorm"
)

// SetBundleCustomName sets or clears the user-defined display name for a non-store bundle.
func (d *Db) SetBundleCustomName(ctx context.Context, bundle, name string) error {
	bundle = strings.TrimSpace(bundle)
	name = strings.TrimSpace(name)
	if bundle == "" {
		return fault.InvalidRequest
	}
	if name == "" {
		_, err := d.conn.ExecContext(ctx, "DELETE FROM bundle_meta WHERE bundle_id=?", bundle)
		return err
	}
	doc := searchnorm.PrepareDoc(name)
	_, err := d.conn.ExecContext(
		ctx,
		`INSERT INTO bundle_meta(bundle_id,custom_name,search_norm,search_compact) VALUES(?,?,?,?)
 ON CONFLICT(bundle_id) DO UPDATE SET custom_name=excluded.custom_name, search_norm=excluded.search_norm, search_compact=excluded.search_compact`,
		bundle, name, doc.IndexNorm(), doc.IndexCompact(),
	)
	return err
}

func bundleCustomNameSubquery(bundleExpr string) string {
	return "COALESCE((SELECT bm.custom_name FROM bundle_meta bm WHERE bm.bundle_id=" + bundleExpr + "),'')"
}

func bundleCustomNameFor(sourceExpr, bundleExpr string) string {
	return "CASE WHEN " + sourceExpr + "!='store' AND COALESCE(" + bundleExpr + ",'')!='' THEN " + bundleCustomNameSubquery(bundleExpr) + " ELSE '' END"
}

func bundleCustomNameExpr(alias string) string {
	p := prefixAlias(alias)
	return bundleCustomNameFor(p+"source", p+"bundle")
}

func bundleMetaMatchPredicate(alias string, q searchnorm.Query) (string, []any) {
	conds, args := searchMatchClauses("bm", q)
	if len(conds) == 0 {
		return "0", nil
	}
	p := prefixAlias(alias)
	pred := "(" + p + "source!='store' AND " + p + "bundle!='' AND EXISTS(" +
		"SELECT 1 FROM bundle_meta bm" +
		" WHERE bm.bundle_id=" + p + "bundle AND bm.custom_name!='' AND (" + strings.Join(conds, " OR ") + ")" +
		"))"
	return pred, args
}
