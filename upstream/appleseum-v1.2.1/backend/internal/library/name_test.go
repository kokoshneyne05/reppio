package library

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExportFilenameFormatsProductsAndManualRenames(t *testing.T) {
	if got := ExportFilename("Strata Archeology", "Т-Банк", "", "1.4.1", 6_736_723_640); got != "Т-Банк (Strata Archeology)_1.4.1_6736723640.ipa" {
		t.Fatalf("unexpected product export filename: %q", got)
	}
	if got := ExportFilename("VK Видео", "vk видео", "", "2.0.0", 123); got != "VK Видео_2.0.0_123.ipa" {
		t.Fatalf("expected matching product and bundle name not to duplicate: %q", got)
	}
	if got := ExportFilename("VK Admin: Manage communities", "", "VK Админ", "1.28.4", 1_219_369_741); got != "VK Админ_1.28.4_1219369741.ipa" {
		t.Fatalf("expected manual rename without original in parens: %q", got)
	}
	if got := ExportFilename("Strata Archeology", "", "", "1.4.1", 6_736_723_640); got != "Strata Archeology_1.4.1_6736723640.ipa" {
		t.Fatalf("unexpected default export filename: %q", got)
	}
	if got := ExportFilename("My App", "", "", "1.0", -1); got != "My App_1.0.ipa" {
		t.Fatalf("unexpected import export filename: %q", got)
	}

	longProduct := strings.Repeat("Банк", 30)
	longBundle := strings.Repeat("ОченьДлинноеИмя", 10)
	got := ExportFilename(longBundle, longProduct, "", "1.0", 42)
	if !utf8.ValidString(got) || !strings.Contains(got, ")_1.0_42.ipa") {
		t.Fatalf("expected closing parenthesis and valid UTF-8 on long product export name, got %q", got)
	}
}
