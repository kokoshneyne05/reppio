package library

import (
	"slices"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/wire"
)

func TestPreflightSignatureMatchesWireValues(t *testing.T) {
	samples := []ipa.CodeSignDetails{
		{Status: ipa.CodeSignAppleAppStore, Integrity: ipa.CodeSignIntegrityValid},
		{Status: ipa.CodeSignAppleDeveloper, Integrity: ipa.CodeSignIntegrityValid, HasProvisioningProfile: true, ProfileType: ipa.ProfileEnterprise},
		{Status: ipa.CodeSignAppleDeveloper, Integrity: ipa.CodeSignIntegrityValid, HasProvisioningProfile: true, ProfileType: ipa.ProfileAppStoreUpload},
		{Status: ipa.CodeSignSelfSigned, Integrity: ipa.CodeSignIntegrityValid},
	}
	for _, sample := range samples {
		got := wire.PreflightSignature(sample.Installability())
		if !slices.Contains(wire.PreflightSignatures, got) {
			t.Fatalf("unexpected PreflightSignature %q for %+v", got, sample)
		}
	}
}
