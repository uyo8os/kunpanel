package terminalx

import "testing"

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
