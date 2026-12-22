package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

const (
	drmKeySelect = `SELECT session_id,dsid,user_id,label,source,key_ids,secrets,status,error,updated_at FROM drm_keys`
)

// DrmKeyRecord represents one account's FairPlay keyring entry bound to a workspace session.
type DrmKeyRecord struct {
	SessionId string
	Dsid      string
	UserId    uint32
	Label     string
	Source    wire.DrmKeySource
	KeyIds    []uint32
	Secrets   []byte
	Status    wire.DrmKeyStatus
	Error     fault.Code
	UpdatedAt string
}

func decodeKeyIds(raw string) ([]uint32, error) {
	if raw == "" {
		return []uint32{}, nil
	}
	var ids []uint32
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []uint32{}
	}
	return ids, nil
}

func scanDrmKeyRow(row scanner) (DrmKeyRecord, error) {
	var rec DrmKeyRecord
	var userId int64
	var keyIdsRaw string
	var secrets []byte
	var status, source, errCode string
	if err := row.Scan(&rec.SessionId, &rec.Dsid, &userId, &rec.Label, &source, &keyIdsRaw, &secrets, &status, &errCode, &rec.UpdatedAt); err != nil {
		return rec, err
	}
	if userId < 0 {
		userId = 0
	}
	rec.UserId = uint32(userId)
	rec.Source = wire.DrmKeySource(source)
	rec.Status = wire.DrmKeyStatus(status)
	rec.Error = fault.Code(errCode)
	rec.Secrets = secrets
	ids, err := decodeKeyIds(keyIdsRaw)
	if err != nil {
		return rec, err
	}
	rec.KeyIds = ids
	return rec, nil
}

// HasReadyDrmKey reports whether the session already stores a decrypted-capable FairPlay key for dsid.
func (d *Db) HasReadyDrmKey(ctx context.Context, sessionId, dsid string) (bool, error) {
	return exists(ctx, d.conn, "SELECT 1 FROM drm_keys WHERE session_id=? AND dsid=? AND status=? AND secrets IS NOT NULL",
		sessionId, dsid, wire.DrmReady)
}

// HasAnyReadyDrmKey reports whether the session stores at least one ready FairPlay key.
func (d *Db) HasAnyReadyDrmKey(ctx context.Context, sessionId string) (bool, error) {
	return exists(ctx, d.conn, "SELECT 1 FROM drm_keys WHERE session_id=? AND status=? AND secrets IS NOT NULL",
		sessionId, wire.DrmReady)
}

// GetDrmKey returns the stored DRM key record (or fault.NotFound if absent).
func (d *Db) GetDrmKey(ctx context.Context, sessionId, dsid string) (DrmKeyRecord, error) {
	rec, err := scanDrmKeyRow(d.conn.QueryRowContext(ctx, drmKeySelect+` WHERE session_id=? AND dsid=?`, sessionId, dsid))
	if err != nil {
		return rec, found(err)
	}
	return rec, nil
}

// ListDrmKeys returns all ready DRM key entries stored in the session's keyring.
func (d *Db) ListDrmKeys(ctx context.Context, sessionId string) ([]DrmKeyRecord, error) {
	return collect(ctx, d.conn, scanDrmKeyRow, drmKeySelect+` WHERE session_id=? AND status=? AND secrets IS NOT NULL ORDER BY updated_at DESC, dsid ASC`,
		sessionId, wire.DrmReady)
}

// ListDrmKeysByUser returns ready DRM key entries matching the given 32-bit FairPlay user selector.
func (d *Db) ListDrmKeysByUser(ctx context.Context, sessionId string, userId uint32) ([]DrmKeyRecord, error) {
	return collect(ctx, d.conn, scanDrmKeyRow, drmKeySelect+` WHERE session_id=? AND user_id=? AND status=? AND secrets IS NOT NULL ORDER BY updated_at DESC`,
		sessionId, int64(userId), wire.DrmReady)
}

// SaveDrmKey inserts or updates a DRM key record in the session's keyring.
// When updating, a blank incoming label preserves any existing label.
func (d *Db) SaveDrmKey(ctx context.Context, rec DrmKeyRecord) error {
	if rec.KeyIds == nil {
		rec.KeyIds = []uint32{}
	}
	keyIdsRaw, err := json.Marshal(rec.KeyIds)
	if err != nil {
		return err
	}
	if rec.UpdatedAt == "" {
		rec.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if rec.Source == "" {
		rec.Source = wire.DrmSourceAuto
	}
	if rec.Status == "" {
		rec.Status = wire.DrmReady
	}
	_, err = d.conn.ExecContext(ctx, `INSERT INTO drm_keys
 (session_id,dsid,user_id,label,source,key_ids,secrets,status,error,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(session_id,dsid) DO UPDATE SET
 user_id=excluded.user_id,
 label=CASE WHEN excluded.label!='' THEN excluded.label ELSE drm_keys.label END,
 source=excluded.source,
 key_ids=excluded.key_ids,
 secrets=excluded.secrets,
 status=excluded.status,
 error=excluded.error,
 updated_at=excluded.updated_at`,
		rec.SessionId, rec.Dsid, int64(rec.UserId), rec.Label, rec.Source, string(keyIdsRaw), rec.Secrets,
		rec.Status, rec.Error, rec.UpdatedAt)
	return err
}

// MarkDrmKeyStatus records progress or failure for an account's DRM key fetch
// without overwriting an already ready encrypted key row.
func (d *Db) MarkDrmKeyStatus(ctx context.Context, sessionId, dsid, label string, status wire.DrmKeyStatus, code fault.Code) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.conn.ExecContext(ctx, `INSERT INTO drm_keys
 (session_id,dsid,user_id,label,source,key_ids,secrets,status,error,updated_at)
 VALUES(?,?,0,?,'auto','[]',NULL,?,?,?)
 ON CONFLICT(session_id,dsid) DO UPDATE SET
 label=CASE WHEN excluded.label!='' THEN excluded.label ELSE drm_keys.label END,
 status=CASE WHEN drm_keys.status='ready' AND drm_keys.secrets IS NOT NULL THEN drm_keys.status ELSE excluded.status END,
 error=CASE WHEN drm_keys.status='ready' AND drm_keys.secrets IS NOT NULL THEN drm_keys.error ELSE excluded.error END,
 updated_at=CASE WHEN drm_keys.status='ready' AND drm_keys.secrets IS NOT NULL THEN drm_keys.updated_at ELSE excluded.updated_at END`,
		sessionId, dsid, label, status, code, now)
	return err
}

// DeleteDrmKey removes one account's DRM key entry from the session keyring.
func (d *Db) DeleteDrmKey(ctx context.Context, sessionId, dsid string) error {
	n, err := changed(ctx, d.conn, "DELETE FROM drm_keys WHERE session_id=? AND dsid=?", sessionId, dsid)
	if err != nil {
		return err
	}
	if n == 0 {
		return fault.NotFound
	}
	return nil
}

// ClearDrmKey wipes the encrypted secret for dsid while keeping an 'absent'
// tombstone so automatic startup/unlock enrollment does not re-fetch it.
func (d *Db) ClearDrmKey(ctx context.Context, sessionId, dsid string) error {
	n, err := changed(ctx, d.conn, `UPDATE drm_keys
 SET user_id=0,key_ids='[]',secrets=NULL,status=?,error='',updated_at=''
 WHERE session_id=? AND dsid=? AND status=? AND secrets IS NOT NULL`,
		wire.DrmAbsent, sessionId, dsid, wire.DrmReady)
	if err != nil {
		return err
	}
	if n == 0 {
		return fault.NotFound
	}
	return nil
}

func deleteSessionDrmKeysTx(ctx context.Context, tx *sql.Tx, sessionId string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM drm_keys WHERE session_id=?", sessionId)
	return err
}
