package storeindex

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"

	"appleseum/backend/internal/artwork"
)

// ValidIconName reports whether name matches the 16-hex PNG convention used in icons.zip.
func ValidIconName(name string) bool {
	return len(name) == iconHashHexLen+len(".png") &&
		strings.HasSuffix(name, ".png") &&
		isLowerHex(name[:iconHashHexLen], iconHashHexLen)
}

// NormalizeIcon decodes and resizes raw icon bytes via artwork.Normalize and returns its <16-hex>.png name.
func NormalizeIcon(raw []byte) (filename string, pngBytes []byte, err error) {
	pngBytes, err = artwork.Normalize(raw)
	if err != nil {
		return "", nil, err
	}
	return iconFilename(pngBytes), pngBytes, nil
}

// BuildIconsZip packs the unique subset of icons referenced by referenced into a deterministic Store-only ZIP.
// When referenced contains no icons, it returns nil bytes and a zero AssetFile.
func BuildIconsZip(icons map[string][]byte, referenced []string) ([]byte, AssetFile, error) {
	seen := make(map[string]bool, len(referenced))
	names := make([]string, 0, len(referenced))
	for _, name := range referenced {
		if name == "" || seen[name] {
			continue
		}
		if !ValidIconName(name) {
			return nil, AssetFile{}, fmt.Errorf("storeindex: invalid referenced icon name %q", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, AssetFile{}, nil
	}
	slices.Sort(names)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		data, ok := icons[name]
		if !ok || len(data) == 0 {
			return nil, AssetFile{}, fmt.Errorf("storeindex: missing icon bytes for %s", name)
		}
		if len(data) > maxIconFileBytes {
			return nil, AssetFile{}, fmt.Errorf("storeindex: icon %s exceeds maximum size", name)
		}
		if got := iconFilename(data); got != name {
			return nil, AssetFile{}, fmt.Errorf("storeindex: icon %s content hash mismatch (got %s)", name, got)
		}
		hdr := &zip.FileHeader{
			Name:     name,
			Method:   zip.Store,
			Modified: deterministicZipTime(),
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return nil, AssetFile{}, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, AssetFile{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, AssetFile{}, err
	}

	rawZip := buf.Bytes()
	sum := sha256.Sum256(rawZip)
	return rawZip, AssetFile{
		Size:   uint64(len(rawZip)),
		Sha256: hex.EncodeToString(sum[:]),
	}, nil
}

// ReadIconsZip validates and unpacks an icons.zip archive into a map keyed by <16-hex>.png.
func ReadIconsZip(zipBytes []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, fmt.Errorf("storeindex: open icons.zip: %w", err)
	}
	if len(zr.File) > maxIconsEntries {
		return nil, fmt.Errorf("storeindex: icons.zip exceeds maximum entry count")
	}

	out := make(map[string][]byte, len(zr.File))
	var totalBytes uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || strings.ContainsAny(f.Name, "/\\") || !ValidIconName(f.Name) {
			return nil, fmt.Errorf("storeindex: invalid icon archive entry %q", f.Name)
		}
		if f.UncompressedSize64 > maxIconFileBytes {
			return nil, fmt.Errorf("storeindex: icon %q exceeds maximum size", f.Name)
		}
		if totalBytes+f.UncompressedSize64 > maxIconsTotalBytes {
			return nil, fmt.Errorf("storeindex: icons.zip exceeds maximum total uncompressed size")
		}
		if _, dup := out[f.Name]; dup {
			return nil, fmt.Errorf("storeindex: duplicate icon archive entry %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(rc, maxIconFileBytes+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if len(raw) > maxIconFileBytes {
			return nil, fmt.Errorf("storeindex: icon %q exceeds maximum size", f.Name)
		}
		totalBytes += uint64(len(raw))
		if totalBytes > maxIconsTotalBytes {
			return nil, fmt.Errorf("storeindex: icons.zip exceeds maximum total uncompressed size")
		}
		if got := iconFilename(raw); got != f.Name {
			return nil, fmt.Errorf("storeindex: icon %q hash mismatch (got %s)", f.Name, got)
		}
		out[f.Name] = raw
	}
	return out, nil
}

// ReferencedIcons returns the deduplicated sorted list of non-empty icon filenames in idx.Products and idx.Bundles.
func ReferencedIcons(idx Index) []string {
	seen := make(map[string]bool, len(idx.Products)+len(idx.Bundles))
	var out []string
	collect := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, prod := range idx.Products {
		collect(prod.Icon)
	}
	for _, b := range idx.Bundles {
		collect(b.Icon)
	}
	slices.Sort(out)
	return out
}

func iconFilename(pngBytes []byte) string {
	sum := sha256.Sum256(pngBytes)
	return hex.EncodeToString(sum[:])[:iconHashHexLen] + ".png"
}
