package nativepma

import "testing"

func TestCheckReleaseSigner(t *testing.T) {
	const subkey = "1234567890123456789012345678901234567890"
	signed := "[GNUPG:] VALIDSIG " + subkey + " 2025-10-08 1759881600 0 4 0 1 10 00 "
	for _, tc := range []struct {
		name   string
		status string
		valid  bool
	}{
		{"release signer", signed + phpMyAdminReleaseKey + "\n", true},
		{"legacy signer", signed + phpMyAdminLegacyKey + "\n", true},
		{"unknown signer", signed + subkey + "\n", false},
		{"no primary fingerprint", signed, false},
		{"expired signer", "[GNUPG:] EXPKEYSIG issuer\n" + signed + phpMyAdminReleaseKey + "\n", false},
		{"revoked signer", "[GNUPG:] REVKEYSIG issuer\n" + signed + phpMyAdminReleaseKey + "\n", false},
		{"good status without fingerprint", "[GNUPG:] GOODSIG issuer\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkReleaseSigner(tc.status); (err == nil) != tc.valid {
				t.Fatalf("checkReleaseSigner() = %v, valid = %v", err, tc.valid)
			}
		})
	}
}
