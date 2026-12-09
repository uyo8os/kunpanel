package terminalx

import (
	"path/filepath"
	"testing"
)

func TestSiteTicketScope(t *testing.T) {
	ticket := IssueTicket("site_1")
	if ticket == "" || ConsumeTicket(ticket, "") || ConsumeTicket(ticket, "site_2") {
		t.Fatal("site ticket was accepted outside its scope")
	}
	if !ConsumeTicket(ticket, "site_1") || ConsumeTicket(ticket, "site_1") {
		t.Fatal("site ticket must work exactly once")
	}
	global := IssueTicket("")
	if ConsumeTicket(global, "site_1") || !ConsumeTicket(global, "") {
		t.Fatal("global ticket scope changed")
	}
}

func TestStartDirectory(t *testing.T) {
	path := t.TempDir()
	if got, err := StartDirectory(path); err != nil || got != path {
		t.Fatalf("terminal selected %q: %v", got, err)
	}
	for _, invalid := range []string{"relative", filepath.Join(path, "missing")} {
		if _, err := StartDirectory(invalid); err == nil {
			t.Errorf("accepted invalid terminal directory %q", invalid)
		}
	}
}
