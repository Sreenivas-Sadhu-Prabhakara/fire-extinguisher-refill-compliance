package fireext

import (
	"net/url"
	"strings"
	"testing"
)

func siteWithWork(t *testing.T) *Register {
	t.Helper()
	r := testRegister(t, "2026-12-15T10:30:00Z")
	if _, err := r.PutSite(Site{
		Code: "MLA-B", Name: "Tower B, Makati", Client: "Acme Holdings",
		Regime: Philippines, Contact: "+63 917 555 0100", ContactName: "Ms Reyes",
	}); err != nil {
		t.Fatal(err)
	}
	addUnit(t, r, "EXT-A", "MLA-B", TypeDryPowder, "6", "kg")
	addUnit(t, r, "EXT-B", "MLA-B", TypeCO2, "4.5", "kg") // no interval covers it
	line, err := r.PutInterval(interval(KindRefill, TypeDryPowder, Philippines, 12))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmInterval(line.ID, "M. Santos"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-A", Kind: KindRefill, ServicedOn: MustParseDate("2025-06-01")}); err != nil {
		t.Fatal(err)
	}
	r.Settings.Company = "Southside Fire Services"
	return r
}

// A reminder is PREPARED. Nothing is sent, nothing reads as sent, and the two
// links are links the operator taps from their own phone.
func TestReminderIsPreparedNotSent(t *testing.T) {
	r := siteWithWork(t)

	prepared, err := r.PrepareReminder("MLA-B", MustParseDate("2026-12-15"), "M. Santos")
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Sent() {
		t.Fatal("a freshly prepared reminder reads as sent")
	}
	if prepared.SentConfirmedAt != nil {
		t.Fatal("sentConfirmedAt was set by the tool")
	}
	if prepared.Status() != "prepared, not sent" {
		t.Errorf("status = %q", prepared.Status())
	}
	if prepared.PreparedAt.IsZero() {
		t.Error("preparedAt was not set")
	}

	// The links carry the text and the normalised number; nothing fetches them.
	if !strings.HasPrefix(prepared.WhatsAppLink, "https://wa.me/639175550100?text=") {
		t.Errorf("whatsapp link = %q", prepared.WhatsAppLink)
	}
	if !strings.HasPrefix(prepared.SMSLink, "sms:+639175550100?body=") {
		t.Errorf("sms link = %q", prepared.SMSLink)
	}
	decoded, err := url.QueryUnescape(strings.SplitN(prepared.WhatsAppLink, "text=", 2)[1])
	if err != nil {
		t.Fatal(err)
	}
	if decoded != prepared.Text {
		t.Error("the link does not carry the text that was prepared")
	}
}

// Confirming is the operator's own statement, it needs a name, and it happens
// once: there is no un-send, because the thing recorded happened outside this
// tool.
func TestConfirmSentIsOneWayAndNeedsAName(t *testing.T) {
	r := siteWithWork(t)
	prepared, err := r.PrepareReminder("MLA-B", MustParseDate("2026-12-15"), "M. Santos")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := r.ConfirmSent(prepared.ID, "  ", "whatsapp", ""); err == nil {
		t.Error("a reminder was marked sent by nobody")
	}
	sent, err := r.ConfirmSent(prepared.ID, "M. Santos", "whatsapp", "read receipt seen")
	if err != nil {
		t.Fatal(err)
	}
	if !sent.Sent() || sent.SentConfirmedAt == nil {
		t.Fatal("confirming did not record it")
	}
	if !strings.Contains(sent.Status(), "marked sent by M. Santos") {
		t.Errorf("status = %q", sent.Status())
	}
	if _, err := r.ConfirmSent(prepared.ID, "someone else", "sms", ""); err == nil {
		t.Fatal("a reminder was marked sent twice")
	}
	if _, err := r.ConfirmSent("r-999999", "M. Santos", "sms", ""); err == nil {
		t.Fatal("an unprepared reminder was marked sent")
	}
}

// The message leads with what cannot be answered and never claims the client is
// compliant.
func TestReminderTextLeadsWithWhatCannotBeAnswered(t *testing.T) {
	r := siteWithWork(t)
	rollup, err := r.Rollup("MLA-B", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	text := ComposeReminder(rollup, r.Settings.Company)

	if !strings.Contains(text, "Southside Fire Services") {
		t.Error("the contractor's own name is not on the message")
	}
	if !strings.Contains(text, "Tower B, Makati") || !strings.Contains(text, "Acme Holdings") {
		t.Error("the message does not name the site")
	}
	if !strings.Contains(text, "overdue by") {
		t.Errorf("the overdue unit is not in the message:\n%s", text)
	}
	if !strings.Contains(text, "no interval set") {
		t.Errorf("the unit with no interval is not in the message:\n%s", text)
	}
	if !strings.Contains(text, "we cannot say whether they are due") {
		t.Errorf("the message does not admit what it cannot say:\n%s", text)
	}
	if !strings.Contains(text, "We are not saying they are in order") {
		t.Errorf("the message does not rule out the reassuring reading:\n%s", text)
	}
	if !strings.Contains(text, "draft status, not a certificate") {
		t.Errorf("a draft roll-up produced a message that does not say so:\n%s", text)
	}
	for _, forbidden := range []string{"compliant", "certified", "fully compliant", "FSIC issued"} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(forbidden)) {
			t.Errorf("the message claims %q:\n%s", forbidden, text)
		}
	}
	// The unit's location goes in, because the client has to find it.
	if !strings.Contains(text, "ground floor lobby") {
		t.Errorf("the message does not say where the unit is:\n%s", text)
	}
}

// A site with nothing outstanding says so plainly rather than producing an empty
// list that reads as a clean bill of health by omission.
func TestReminderForAQuietSiteSaysSo(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	if _, err := r.PutSite(Site{Code: "Q", Name: "Quiet House", Regime: India, Contact: "+91 98765 43210"}); err != nil {
		t.Fatal(err)
	}
	addUnit(t, r, "EXT-Q", "Q", TypeWater, "9", "L")
	for _, kind := range IntervalKinds() {
		line, _ := r.PutInterval(interval(kind, TypeWater, India, 12))
		if _, err := r.ConfirmInterval(line.ID, "R. Kumar"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Append(ServiceEntry{Tag: "EXT-Q", Kind: kind, ServicedOn: MustParseDate("2026-12-01")}); err != nil {
			t.Fatal(err)
		}
	}
	rollup, err := r.Rollup("Q", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	text := ComposeReminder(rollup, "")
	if !strings.Contains(text, "Nothing on this site needs attention on this date.") {
		t.Fatalf("quiet-site message:\n%s", text)
	}
	if strings.Contains(text, "draft status") {
		t.Errorf("a fully configured site produced a draft message:\n%s", text)
	}
}

// A number too short to carry a country code produces no link at all, rather
// than a wa.me link that opens a chat with nobody.
func TestNumberNeedsACountryCode(t *testing.T) {
	for _, bad := range []string{"", "  ", "98765", "555-0100"} {
		if _, err := NormaliseNumber(bad); err == nil {
			t.Errorf("%q was accepted as a messaging number", bad)
		}
	}
	digits, err := NormaliseNumber("+91 (98765) 43210")
	if err != nil || digits != "919876543210" {
		t.Fatalf("digits = %q, %v", digits, err)
	}
	if _, err := NormaliseNumber("+9112345678901234567"); err == nil {
		t.Error("a number longer than any international number was accepted")
	}
}

// A site with no contact number cannot have a reminder prepared for it, and the
// error says what to do.
func TestPrepareNeedsAContactNumber(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	if _, err := r.PutSite(Site{Code: "N", Name: "No Number", Regime: India}); err != nil {
		t.Fatal(err)
	}
	_, err := r.PrepareReminder("N", MustParseDate("2026-12-15"), "R. Kumar")
	if err == nil {
		t.Fatal("a reminder was prepared with nowhere to send it")
	}
	if !strings.Contains(err.Error(), "add a contact number") {
		t.Errorf("err = %v", err)
	}
	if len(r.Reminders) != 0 {
		t.Error("a failed prepare still filed a reminder")
	}
}

// A long register does not silently drop the units that do not fit in a link: it
// says how many more there are.
func TestLongReminderSaysHowManyMore(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	if _, err := r.PutSite(Site{Code: "BIG", Name: "Big Mall", Regime: Philippines, Contact: "+63 917 555 0100"}); err != nil {
		t.Fatal(err)
	}
	for i := range 40 {
		tag := "EXT-" + string(rune('A'+i%26)) + string(rune('0'+i/26))
		addUnit(t, r, tag, "BIG", TypeCO2, "4.5", "kg")
	}
	rollup, err := r.Rollup("BIG", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	text := ComposeReminder(rollup, "Southside Fire Services")
	if !strings.Contains(text, "more units") {
		t.Fatalf("a message with 40 units needing attention did not say how many were left out:\n%s", text)
	}
	if len([]rune(text)) > MaxReminderRunes+200 {
		t.Errorf("message is %d runes", len([]rune(text)))
	}
}
