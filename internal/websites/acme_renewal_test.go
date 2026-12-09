package websites

import (
	"testing"
	"time"
)

func TestCertificateRenewalUsesCurrentExpiryAndOriginalCA(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	c := CertInfo{Name: "site.example(ZeroSSL)", Days: 90, ExpiresAt: now.Add(14 * 24 * time.Hour).Format(time.RFC3339)}
	if days := c.remainingDays(now); days != 14 || days > c.renewDueDays() {
		t.Fatalf("renewal used the stored day count: %d", days)
	}
	if certificateProvider(c) != "zerossl" {
		t.Fatal("legacy certificate did not retain its issuing CA")
	}
	c.Provider, c.Staging = "google", true
	if certificateProvider(c) != "letsencrypt_test" {
		t.Fatal("test certificate must renew in the test environment")
	}
}

func TestACMEProviderSwitchPreservesPreviousAccount(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	if err := SetACMEConfigEx("admin@example.net", "google", "fixture-kid", "fixture-hmac"); err != nil {
		t.Fatal(err)
	}
	if err := SetACMEConfigEx("admin@example.net", "letsencrypt", "", ""); err != nil {
		t.Fatal(err)
	}
	active := loadACMEAccount()
	previous, err := acmeProviderAccount(active, "google")
	if err != nil || previous.EABKeyID != "fixture-kid" || active.Provider != "letsencrypt" || active.EABKeyID != "" {
		t.Fatalf("provider settings were mixed or lost: %v", err)
	}
}
