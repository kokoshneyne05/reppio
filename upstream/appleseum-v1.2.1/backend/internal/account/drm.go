package account

import (
	"cmp"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"appleseum/backend/internal/fault"
)

const (
	portableDrmKeyVersion = 1
	maxPortableDrmKeys    = 64
)

type portableKeyJson struct {
	Id  uint32 `json:"id"`
	Key string `json:"key"`
}

type portableDrmPayload struct {
	V     int               `json:"v"`
	Dsid  string            `json:"dsid"`
	User  string            `json:"user"`
	Keys  []portableKeyJson `json:"keys"`
	Label string            `json:"label,omitempty"`
}

// EncodePortableDrmKey encodes an account's DRM keys into both a pure base64 token
// (without any custom prefix) and formatted JSON for file download.
func EncodePortableDrmKey(secret DrmKeySecret, label string) (token string, prettyJson string, err error) {
	if secret.Dsid == 0 || secret.User == 0 || len(secret.Keys) == 0 || len(secret.Keys) > maxPortableDrmKeys {
		return "", "", fault.InvalidDrmKey
	}
	sorted := slices.Clone(secret.Keys)
	defer func() {
		for i := range sorted {
			clear(sorted[i].ModelKey[:])
			sorted[i].KeyId = 0
		}
	}()
	slices.SortFunc(sorted, func(a, b DrmKeyEntry) int {
		return cmp.Compare(a.KeyId, b.KeyId)
	})
	var userBuf [4]byte
	binary.BigEndian.PutUint32(userBuf[:], secret.User)
	keys := make([]portableKeyJson, len(sorted))
	for i, item := range sorted {
		keys[i] = portableKeyJson{
			Id:  item.KeyId,
			Key: hex.EncodeToString(item.ModelKey[:]),
		}
	}
	doc := portableDrmPayload{
		V:     portableDrmKeyVersion,
		Dsid:  strconv.FormatUint(secret.Dsid, 10),
		User:  hex.EncodeToString(userBuf[:]),
		Keys:  keys,
		Label: strings.TrimSpace(label),
	}
	compact, err := json.Marshal(doc)
	if err != nil {
		return "", "", err
	}
	defer clear(compact)
	pretty, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", "", err
	}
	defer clear(pretty)
	pretty = append(pretty, '\n')
	return base64.StdEncoding.EncodeToString(compact), string(pretty), nil
}

// DecodePortableDrmKey accepts either a pure base64-encoded JSON blob or raw JSON text.
func DecodePortableDrmKey(input string) (DrmKeySecret, string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return DrmKeySecret{}, "", fault.InvalidDrmKey
	}
	var jsonBytes []byte
	if strings.HasPrefix(trimmed, "{") {
		jsonBytes = []byte(trimmed)
	} else {
		compact := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, trimmed)
		decoded, err := decodeBase64Flexible(compact)
		if err != nil {
			return DrmKeySecret{}, "", fault.InvalidDrmKey
		}
		jsonBytes = decoded
	}
	defer clear(jsonBytes)

	var doc portableDrmPayload
	if err := json.Unmarshal(jsonBytes, &doc); err != nil {
		return DrmKeySecret{}, "", fault.InvalidDrmKey
	}
	if doc.V != portableDrmKeyVersion || len(doc.Keys) == 0 || len(doc.Keys) > maxPortableDrmKeys {
		return DrmKeySecret{}, "", fault.InvalidDrmKey
	}
	dsid, err := strconv.ParseUint(strings.TrimSpace(doc.Dsid), 10, 64)
	if err != nil || dsid == 0 {
		return DrmKeySecret{}, "", fault.InvalidDrmKey
	}
	userHex := strings.TrimPrefix(strings.TrimSpace(strings.ToLower(doc.User)), "0x")
	userRaw, err := hex.DecodeString(userHex)
	if err != nil || len(userRaw) != 4 {
		return DrmKeySecret{}, "", fault.InvalidDrmKey
	}
	user := binary.BigEndian.Uint32(userRaw)
	if user == 0 {
		return DrmKeySecret{}, "", fault.InvalidDrmKey
	}

	byId := make(map[uint32]DrmKeyEntry, len(doc.Keys))
	for _, k := range doc.Keys {
		rawKey, err := hex.DecodeString(strings.TrimSpace(k.Key))
		if err != nil || len(rawKey) != 16 {
			return DrmKeySecret{}, "", fault.InvalidDrmKey
		}
		var modelKey [16]byte
		copy(modelKey[:], rawKey)
		clear(rawKey)
		byId[k.Id] = DrmKeyEntry{KeyId: k.Id, ModelKey: modelKey}
		clear(modelKey[:])
	}
	entries := make([]DrmKeyEntry, 0, len(byId))
	for _, entry := range byId {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b DrmKeyEntry) int {
		return cmp.Compare(a.KeyId, b.KeyId)
	})
	return DrmKeySecret{
		Dsid: dsid,
		User: user,
		Keys: entries,
	}, strings.TrimSpace(doc.Label), nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if out, err := enc.DecodeString(s); err == nil {
			return out, nil
		}
	}
	return nil, fault.InvalidDrmKey
}

// MergeDrmKeySecrets combines existing and incoming key generations for one account.
func MergeDrmKeySecrets(existing, incoming DrmKeySecret) DrmKeySecret {
	byId := make(map[uint32]DrmKeyEntry, len(existing.Keys)+len(incoming.Keys))
	for _, entry := range existing.Keys {
		byId[entry.KeyId] = entry
	}
	for _, entry := range incoming.Keys {
		byId[entry.KeyId] = entry
	}
	out := make([]DrmKeyEntry, 0, len(byId))
	for _, entry := range byId {
		out = append(out, entry)
	}
	slices.SortFunc(out, func(a, b DrmKeyEntry) int {
		return cmp.Compare(a.KeyId, b.KeyId)
	})
	dsid := incoming.Dsid
	if dsid == 0 {
		dsid = existing.Dsid
	}
	user := incoming.User
	if user == 0 {
		user = existing.User
	}
	return DrmKeySecret{Dsid: dsid, User: user, Keys: out}
}

// DrmUserHex formats a 32-bit FairPlay user selector as 8 lowercase hex characters.
func DrmUserHex(user uint32) string {
	if user == 0 {
		return ""
	}
	return fmt.Sprintf("%08x", user)
}

// DrmKeyIdsInt64 converts uint32 key_ids into wire-safe int64 slice.
func DrmKeyIdsInt64(ids []uint32) []int64 {
	out := make([]int64, len(ids))
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}
