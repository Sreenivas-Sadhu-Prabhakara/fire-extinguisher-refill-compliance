package fireext

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Reminder is a renewal message this tool has PREPARED. It has not been sent.
//
// This program makes no outbound network connection of any kind — no SMS
// gateway, no WhatsApp Business API, no mail server. What it does is write the
// message and hand over a link the operator taps on their own phone or desktop,
// in their own WhatsApp or their own messaging app, from their own number.
//
// So the record keeps two things strictly apart:
//
//   - PreparedAt — this tool wrote the text. Always set.
//   - SentConfirmedAt — a human came back and said they had sent it. Set only by
//     the operator, once, and never by the tool.
//
// Nothing in the interface says "sent" unless SentConfirmedAt is set, and
// confirming is one-way: there is no un-send, because the claim being recorded is
// the operator's own statement about something that happened outside this tool.
type Reminder struct {
	ID       string `json:"id"`
	Seq      int    `json:"seq"`
	SiteCode string `json:"siteCode"`
	// To is the number as the operator keeps it. Digits is the normalised form
	// the links are built from, kept so the record shows both.
	To     string `json:"to"`
	Digits string `json:"digits"`
	ToName string `json:"toName"`
	// Text is the message body, written from the roll-up at the time.
	Text string `json:"text"`
	// WhatsAppLink and SMSLink are the two links the operator taps. They open
	// the operator's own app with the text filled in; neither is fetched here.
	WhatsAppLink string `json:"whatsAppLink"`
	SMSLink      string `json:"smsLink"`
	// AsOf is the day the message's figures were worked out on, so a message
	// confirmed as sent three weeks later is readable against the right day.
	AsOf       Date      `json:"asOf"`
	PreparedAt time.Time `json:"preparedAt"`
	PreparedBy string    `json:"preparedBy"`
	// SentConfirmedAt is nil until the operator confirms. Nothing reads as sent
	// while it is nil.
	SentConfirmedAt *time.Time `json:"sentConfirmedAt"`
	SentBy          string     `json:"sentBy"`
	// SentVia is what the operator says they used: whatsapp, sms, call, email,
	// in person. It is their word, recorded as their word.
	SentVia string `json:"sentVia"`
	Note    string `json:"note"`
}

// Sent reports whether a human has confirmed this one went out. Prepared is not
// sent, and the interface asks this question rather than looking at PreparedAt.
func (r Reminder) Sent() bool { return r.SentConfirmedAt != nil }

// Status is the word shown against a reminder. There are exactly two.
func (r Reminder) Status() string {
	if r.Sent() {
		return "marked sent by " + orSomebody(r.SentBy)
	}
	return "prepared, not sent"
}

// digitsPattern strips a number down to the digits a link needs.
var digitsPattern = regexp.MustCompile(`[^0-9]`)

// NormaliseNumber reduces a number to digits and checks it is long enough to be
// a real international number.
//
// A wa.me link needs the full number including the country code and no plus, and
// a number entered as a local nine-digit mobile will open a chat with the wrong
// person or none at all. So a number that is too short to carry a country code is
// refused at the point the reminder is prepared, rather than producing a link
// that silently goes nowhere.
func NormaliseNumber(raw string) (string, error) {
	digits := digitsPattern.ReplaceAllString(raw, "")
	if digits == "" {
		return "", fmt.Errorf("no number to send to: add a contact number to the site first")
	}
	if len(digits) < 10 {
		return "", fmt.Errorf("%q has only %s: a WhatsApp or SMS link needs the full number including the country code, such as 91 for India or 63 for the Philippines", raw, plural(len(digits), "digit", "digits"))
	}
	if len(digits) > 15 {
		return "", fmt.Errorf("%q has %d digits, more than any international number (15 at most)", raw, len(digits))
	}
	return digits, nil
}

// WhatsAppLink builds the wa.me link. It is a link, not a request: nothing here
// opens it.
func WhatsAppLink(digits, text string) string {
	return "https://wa.me/" + digits + "?text=" + url.QueryEscape(text)
}

// SMSLink builds the sms: link, which the operator's own messaging app handles.
func SMSLink(digits, text string) string {
	return "sms:+" + digits + "?body=" + url.QueryEscape(text)
}

// MaxReminderRunes keeps a prepared message inside what a messaging app will
// carry in a link without truncating it somewhere unhelpful. Where a site has
// more units than fit, the message names the worst and says how many more there
// are — it never silently drops the rest.
const MaxReminderRunes = 900

// ComposeReminder writes the message for one site from its roll-up.
//
// The text leads with what cannot be answered, in the same order the headline
// does, because a client reading "3 units are in order" first will stop reading.
// It never claims the client is compliant or certified, and it never states an
// interval figure without saying where that figure came from.
func ComposeReminder(rollup SiteRollup, company string) string {
	site := rollup.Site
	var b strings.Builder
	if strings.TrimSpace(company) != "" {
		fmt.Fprintf(&b, "%s — fire extinguisher service status\n", strings.TrimSpace(company))
	} else {
		b.WriteString("Fire extinguisher service status\n")
	}
	fmt.Fprintf(&b, "%s", site.Name)
	if strings.TrimSpace(site.Client) != "" {
		fmt.Fprintf(&b, " (%s)", site.Client)
	}
	fmt.Fprintf(&b, "\nAs at %s\n\n", rollup.AsOf)

	listed := 0
	more := 0
	for _, row := range rollup.Rows {
		if !row.Worst.NeedsAction() {
			continue
		}
		line := fmt.Sprintf("- %s", row.Unit.Tag)
		if where := strings.TrimSpace(row.Unit.Location); where != "" {
			line += fmt.Sprintf(" (%s)", where)
		}
		line += fmt.Sprintf(": %s %s — %s\n", row.Unit.Capacity, row.Unit.Type.Label(), row.Worst.Label)
		if b.Len()+len(line) > MaxReminderRunes {
			more++
			continue
		}
		b.WriteString(line)
		listed++
	}
	if listed == 0 && more == 0 {
		b.WriteString("Nothing on this site needs attention on this date.\n")
	}
	if more > 0 {
		fmt.Fprintf(&b, "...and %s needing attention, in the full report.\n", plural(more, "more unit", "more units"))
	}
	b.WriteString("\n")
	if rollup.Counts.Unconfigured > 0 {
		fmt.Fprintf(&b, "%s on this site: our records do not yet carry a service interval we can apply, so we cannot say whether they are due. We are not saying they are in order.\n",
			plural(rollup.Counts.Unconfigured, "unit", "units"))
	}
	if rollup.Draft {
		b.WriteString("This is a draft status, not a certificate. ")
	}
	b.WriteString("Dates are from our service records and the intervals we have recorded against each class of extinguisher. Please reply to arrange a visit.")

	text := b.String()
	if len([]rune(text)) > MaxReminderRunes+200 {
		runes := []rune(text)
		text = string(runes[:MaxReminderRunes+200])
	}
	return text
}
