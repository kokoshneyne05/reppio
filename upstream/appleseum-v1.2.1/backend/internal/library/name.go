package library

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFilenamePartBytes     = 80
	maxCombinedPartHalfBytes = 60
)

func safeFilenamePart(value string, maxBytes int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\<>:"|?*`, r) {
			return '_'
		}
		return r
	}, value)
	value = strings.Trim(value, " .")
	for len(value) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(value)
		value = value[:len(value)-size]
	}
	return value
}

func formatExportFilename(displayPart, versionPart string, appId int64) string {
	if appId < 0 {
		return fmt.Sprintf("%s_%s.ipa", displayPart, versionPart)
	}
	return fmt.Sprintf("%s_%s_%d.ipa", displayPart, versionPart, appId)
}

// ExportFilename formats an exported IPA filename using the store product name
// ("Product (Bundle)") when present and distinct, or customName alone when renamed manually.
func ExportFilename(origName, productName, customName, version string, appId int64) string {
	versionPart := safeFilenamePart(version, maxFilenamePartBytes)
	trimmedOrig := strings.TrimSpace(origName)
	trimmedProduct := strings.TrimSpace(productName)
	if trimmedProduct != "" && !strings.EqualFold(trimmedProduct, trimmedOrig) {
		pSafe := safeFilenamePart(trimmedProduct, maxCombinedPartHalfBytes)
		oSafe := safeFilenamePart(trimmedOrig, maxCombinedPartHalfBytes)
		var display string
		switch {
		case pSafe != "" && oSafe != "":
			display = pSafe + " (" + oSafe + ")"
		case pSafe != "":
			display = pSafe
		default:
			display = oSafe
		}
		return formatExportFilename(display, versionPart, appId)
	}
	if strings.TrimSpace(customName) != "" {
		return formatExportFilename(safeFilenamePart(customName, maxFilenamePartBytes), versionPart, appId)
	}
	return formatExportFilename(safeFilenamePart(origName, maxFilenamePartBytes), versionPart, appId)
}
