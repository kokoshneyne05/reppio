package account

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hyperion-cs/appleseum/applekit"
)

const (
	KeySize = 32
)

const (
	maxSecretsBytes      = 8_388_608
	maxDrmKeySecretBytes = 65_536
	maxStoreTokenBytes   = 4_096
)

type Secrets struct {
	Password      string
	PasswordToken string
	Cookies       []applekit.SessionCookie
}

// Clear overwrites sensitive credential fields inside Secrets.
func (s *Secrets) Clear() {
	if s == nil {
		return
	}
	s.Password = ""
	s.PasswordToken = ""
	clear(s.Cookies)
	s.Cookies = nil
}

// DrmKeyEntry stores one FairPlay model key generation for an Apple account.
type DrmKeyEntry struct {
	KeyId    uint32
	ModelKey [16]byte
}

// DrmKeySecret holds all sensitive FairPlay model keys for one Apple account.
type DrmKeySecret struct {
	Dsid uint64
	User uint32
	Keys []DrmKeyEntry
}

// Clear overwrites sensitive key material inside DrmKeySecret.
func (s *DrmKeySecret) Clear() {
	if s == nil {
		return
	}
	for i := range s.Keys {
		clear(s.Keys[i].ModelKey[:])
		s.Keys[i].KeyId = 0
	}
	s.Dsid = 0
	s.User = 0
	s.Keys = nil
}

var ErrKey = errors.New("session key does not match")

func encodeSecrets(value Secrets) ([]byte, error) {
	var out bytes.Buffer
	err := gob.NewEncoder(&out).Encode(value)
	return out.Bytes(), err
}

func decodeSecrets(raw []byte, value *Secrets) error {
	if len(raw) > maxSecretsBytes {
		return errors.New("stored session exceeds size limit")
	}
	input := bytes.NewReader(raw)
	decoder := gob.NewDecoder(input)
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing session data")
	}
	return nil
}

func Cipher(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("invalid session key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func Seal(key []byte, id string, secrets Secrets) ([]byte, error) {
	box, err := Cipher(key)
	if err != nil {
		return nil, err
	}
	raw, err := encodeSecrets(secrets)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	return box.Seal(nil, nil, raw, []byte(id)), nil
}

func Open(key []byte, id string, sealed []byte) (Secrets, error) {
	var secrets Secrets
	box, err := Cipher(key)
	if err != nil {
		return secrets, err
	}
	raw, err := box.Open(nil, nil, sealed, []byte(id))
	if err != nil {
		return secrets, ErrKey
	}
	defer clear(raw)
	err = decodeSecrets(raw, &secrets)
	return secrets, err
}

func encodeDrmKeySecret(secret DrmKeySecret) ([]byte, error) {
	var out bytes.Buffer
	err := gob.NewEncoder(&out).Encode(secret)
	return out.Bytes(), err
}

func decodeDrmKeySecret(raw []byte, secret *DrmKeySecret) error {
	if len(raw) > maxDrmKeySecretBytes {
		return errors.New("stored DRM key exceeds size limit")
	}
	decoder := gob.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(secret); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing DRM key data")
	}
	return nil
}

// SealDrmKey encrypts an account's FairPlay DRM key material under key,
// authenticated with the session and account DSID.
func SealDrmKey(key []byte, sessionId, dsid string, secret DrmKeySecret) ([]byte, error) {
	box, err := Cipher(key)
	if err != nil {
		return nil, err
	}
	raw, err := encodeDrmKeySecret(secret)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	aad := []byte("drm_key:" + sessionId + ":" + dsid)
	return box.Seal(nil, nil, raw, aad), nil
}

// OpenDrmKey decrypts a sealed account FairPlay DRM key record.
func OpenDrmKey(key []byte, sessionId, dsid string, sealed []byte) (DrmKeySecret, error) {
	var secret DrmKeySecret
	box, err := Cipher(key)
	if err != nil {
		return secret, err
	}
	aad := []byte("drm_key:" + sessionId + ":" + dsid)
	raw, err := box.Open(nil, nil, sealed, aad)
	if err != nil {
		return secret, ErrKey
	}
	defer clear(raw)
	err = decodeDrmKeySecret(raw, &secret)
	return secret, err
}

// SealStoreToken encrypts a GitHub PAT under key, authenticated with the target repository slug.
func SealStoreToken(key []byte, repo, token string) ([]byte, error) {
	if len(token) == 0 || len(token) > maxStoreTokenBytes {
		return nil, errors.New("invalid store token length")
	}
	box, err := Cipher(key)
	if err != nil {
		return nil, err
	}
	raw := []byte(token)
	defer clear(raw)
	aad := []byte("store_token:" + repo)
	return box.Seal(nil, nil, raw, aad), nil
}

// OpenStoreToken decrypts a sealed GitHub PAT for the target repository.
func OpenStoreToken(key []byte, repo string, sealed []byte) (string, error) {
	box, err := Cipher(key)
	if err != nil {
		return "", err
	}
	aad := []byte("store_token:" + repo)
	raw, err := box.Open(nil, nil, sealed, aad)
	if err != nil {
		return "", ErrKey
	}
	defer clear(raw)
	if len(raw) == 0 || len(raw) > maxStoreTokenBytes {
		return "", errors.New("stored token exceeds size limit")
	}
	return string(raw), nil
}

func LoadLocalKey(dir string, required bool) ([]byte, error) {
	path := filepath.Join(dir, "local.key")
	raw, err := os.ReadFile(path)
	if err == nil {
		if len(raw) != KeySize {
			clear(raw)
			return nil, errors.New("invalid local.key; saved secrets were not changed")
		}
		if err = os.Chmod(path, 0600); err != nil {
			clear(raw)
			return nil, err
		}
		return raw, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if required {
		return nil, errors.New("local.key is missing; saved secrets were not changed")
	}
	raw = make([]byte, KeySize)
	if _, err = rand.Read(raw); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		clear(raw)
		return nil, err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		clear(raw)
		return nil, fmt.Errorf("write local.key: %w", err)
	}
	return raw, nil
}
