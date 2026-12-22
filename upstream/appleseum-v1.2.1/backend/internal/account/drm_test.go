package account

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"appleseum/backend/internal/fault"
)

func TestDrmKeySealOpenAndPortableFormat(t *testing.T) {
	sessionKey := make([]byte, KeySize)
	if _, err := rand.Read(sessionKey); err != nil {
		t.Fatal(err)
	}
	secret := DrmKeySecret{
		Dsid: 1_000_000_001,
		User: 0x12345678,
		Keys: []DrmKeyEntry{
			{KeyId: 2, ModelKey: [16]byte{2, 2, 2}},
			{KeyId: 1, ModelKey: [16]byte{1, 1, 1}},
		},
	}

	sealed, err := SealDrmKey(sessionKey, "local", "1000000001", secret)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenDrmKey(sessionKey, "local", "1000000001", sealed)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Dsid != secret.Dsid || opened.User != secret.User || len(opened.Keys) != 2 {
		t.Fatalf("unexpected opened secret: %+v", opened)
	}

	wrongKey := make([]byte, KeySize)
	if _, err := OpenDrmKey(wrongKey, "local", "1000000001", sealed); !errors.Is(err, ErrKey) {
		t.Fatalf("expected ErrKey for wrong key, got %v", err)
	}
	if _, err := OpenDrmKey(sessionKey, "other-session", "1000000001", sealed); !errors.Is(err, ErrKey) {
		t.Fatalf("expected ErrKey for wrong session AAD, got %v", err)
	}

	token, prettyJson, err := EncodePortableDrmKey(secret, "test@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(token, ":") || strings.HasPrefix(token, "appleseum") {
		t.Fatalf("portable token must be raw base64 without prefix: %q", token)
	}

	for _, raw := range []string{token, prettyJson} {
		decoded, label, err := DecodePortableDrmKey(raw)
		if err != nil {
			t.Fatalf("DecodePortableDrmKey failed: %v", err)
		}
		if label != "test@example.test" || decoded.Dsid != secret.Dsid || decoded.User != secret.User ||
			len(decoded.Keys) != 2 || decoded.Keys[0].KeyId != 1 || decoded.Keys[1].KeyId != 2 {
			t.Fatalf("decoded secret mismatch: %+v label=%q", decoded, label)
		}
	}

	if _, _, err := DecodePortableDrmKey("not-valid-base64!"); !errors.Is(err, fault.InvalidDrmKey) {
		t.Fatalf("expected fault.InvalidDrmKey for malformed token, got %v", err)
	}
}
