package fireext

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Regime is the body of rules a site sits under. Refill and pressure-test
// intervals are not the same in the two markets this tool serves, so every
// interval the operator records is filed under one of them and a site in Manila
// can never be measured against a figure read out of an Indian standard.
type Regime string

const (
	India       Regime = "IN"
	Philippines Regime = "PH"
)

// Label names the regime and the instruments the contractor will be working to.
// The instruments are named because they exist; no clause, interval, fee,
// certificate validity or penalty from any of them is asserted anywhere in this
// tool.
func (r Regime) Label() string {
	switch r {
	case India:
		return "India — fire NOC cadence, IS 2190 practice"
	case Philippines:
		return "Philippines — Fire Code (RA 9514), FSIC issued by the BFP"
	default:
		return string(r)
	}
}

// Country names the market in a form that reads inside a sentence, where
// Label() is too long and the bare code too terse.
func (r Regime) Country() string {
	switch r {
	case India:
		return "India"
	case Philippines:
		return "the Philippines"
	default:
		return string(r)
	}
}

// ParseRegime reads a regime from a form or a CSV.
func ParseRegime(raw string) (Regime, error) {
	switch Regime(strings.ToUpper(strings.TrimSpace(raw))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	default:
		return "", fmt.Errorf("%q is not a regime: use IN or PH", raw)
	}
}

// AllRegimes lists them for the interface.
func AllRegimes() []Regime { return []Regime{India, Philippines} }

// ExtType is the extinguishing medium. These classes are the ones the trade and
// both markets' standards actually distinguish, and they matter here for one
// reason: the refill and pressure-test intervals differ between them. The names
// are the trade's; not one interval for any of them is shipped with this tool.
type ExtType string

const (
	TypeWater      ExtType = "water"
	TypeFoam       ExtType = "foam"
	TypeDryPowder  ExtType = "dry-powder"
	TypeCO2        ExtType = "co2"
	TypeCleanAgent ExtType = "clean-agent"
	TypeWetChem    ExtType = "wet-chemical"
	TypeOther      ExtType = "other"
)

// TypeInfo describes one class for the interface.
type TypeInfo struct {
	Code  ExtType `json:"code"`
	Label string  `json:"label"`
	Note  string  `json:"note"`
}

// AllTypes lists the classes with the plain-language note the interface shows.
// Every note describes what the thing is. None of them states an interval.
func AllTypes() []TypeInfo {
	return []TypeInfo{
		{TypeWater, "Water / water-mist", "Stored-pressure or gas-cartridge water, rated in litres."},
		{TypeFoam, "Foam (AFFF / mechanical)", "Water-based with a foam concentrate, rated in litres."},
		{TypeDryPowder, "Dry chemical powder (ABC / BC / D)", "Stored-pressure or cartridge powder, rated in kilograms."},
		{TypeCO2, "Carbon dioxide", "A high-pressure cylinder. The one in this list whose shell failing is itself the hazard."},
		{TypeCleanAgent, "Clean agent (halocarbon / inert gas)", "Gaseous agent for electronics and switch rooms, rated in kilograms."},
		{TypeWetChem, "Wet chemical", "Potassium-salt solution for cooking-oil fires, rated in litres."},
		{TypeOther, "Other", "Anything the list above does not cover. Describe it in the unit's notes."},
	}
}

// ParseType reads a class from a form or a CSV. An unknown value is refused
// rather than quietly filed as "other", because a typo in the class is a typo in
// which interval a unit is measured against.
func ParseType(raw string) (ExtType, error) {
	candidate := ExtType(strings.ToLower(strings.TrimSpace(raw)))
	for _, info := range AllTypes() {
		if info.Code == candidate {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%q is not an extinguisher class this tool knows", raw)
}

// Label is the human name of a class.
func (t ExtType) Label() string {
	for _, info := range AllTypes() {
		if info.Code == t {
			return info.Label
		}
	}
	return string(t)
}

// CapUnit is the unit a capacity is rated in. Powder and gas are rated by mass,
// water and foam by volume, and the two are never compared: a band written for
// units up to 9 kg must not catch a 9-litre water extinguisher.
type CapUnit string

const (
	Kilograms CapUnit = "kg"
	Litres    CapUnit = "L"
)

// ParseCapUnit reads kg or L.
func ParseCapUnit(raw string) (CapUnit, error) {
	switch strings.TrimSpace(raw) {
	case "kg", "KG", "Kg":
		return Kilograms, nil
	case "L", "l", "litre", "litres", "liter", "liters":
		return Litres, nil
	default:
		return "", fmt.Errorf("%q is not a capacity unit: use kg or L", raw)
	}
}

// Capacity is the rating stamped on the body, held as an integer count of
// thousandths of its unit — 4.5 kg is 4500, 9 L is 9000.
//
// It is an integer for the same reason money is an integer here: a capacity
// band in the interval table is compared against it, and a binary float makes
// 4.5 into 4.4999999999999996, which puts a unit on the wrong side of a boundary
// one time in a few thousand. The unit is carried beside the number and printed
// everywhere the number is.
type Capacity struct {
	Milli int     `json:"milli"`
	Unit  CapUnit `json:"unit"`
}

// Zero is a capacity nobody recorded.
func (c Capacity) Zero() bool { return c.Milli == 0 }

// String prints the rating with its unit and no trailing noughts: "4.5 kg",
// "9 L", "2 kg".
func (c Capacity) String() string {
	if c.Milli == 0 {
		return ""
	}
	whole := c.Milli / 1000
	frac := c.Milli % 1000
	if frac == 0 {
		return fmt.Sprintf("%d %s", whole, c.Unit)
	}
	text := strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	return fmt.Sprintf("%d.%s %s", whole, text, c.Unit)
}

// capacityPattern accepts "4.5", "4.50", "9", with up to three decimal places.
var capacityPattern = regexp.MustCompile(`^([0-9]{1,4})(?:\.([0-9]{1,3}))?$`)

// ParseCapacity reads a rating as decimal text and its unit, exactly — the
// string is taken apart and scaled as integers, so nothing ever becomes a
// binary float on the way in. An empty amount is the zero capacity.
func ParseCapacity(amount, unit string) (Capacity, error) {
	amount = strings.TrimSpace(amount)
	if amount == "" {
		return Capacity{}, nil
	}
	parsedUnit, err := ParseCapUnit(unit)
	if err != nil {
		return Capacity{}, err
	}
	match := capacityPattern.FindStringSubmatch(amount)
	if match == nil {
		return Capacity{}, fmt.Errorf("%q is not a capacity: use a number such as 4.5, to three decimal places at most", amount)
	}
	whole, err := strconv.Atoi(match[1])
	if err != nil {
		return Capacity{}, fmt.Errorf("%q is not a capacity", amount)
	}
	frac := 0
	if match[2] != "" {
		padded := (match[2] + "000")[:3]
		frac, err = strconv.Atoi(padded)
		if err != nil {
			return Capacity{}, fmt.Errorf("%q is not a capacity", amount)
		}
	}
	milli := whole*1000 + frac
	if milli == 0 {
		return Capacity{}, fmt.Errorf("a capacity of nought %s is not a rating any extinguisher carries", parsedUnit)
	}
	return Capacity{Milli: milli, Unit: parsedUnit}, nil
}

// Site is one client premises. A regime belongs to the site rather than to each
// unit, because a building is in one country and asking the operator to repeat
// that per cylinder is an invitation to get one of them wrong.
type Site struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Client  string `json:"client"`
	Address string `json:"address"`
	// Contact is whoever the renewal reminder is addressed to. It is a phone
	// number in the form the operator keeps it in; the tool normalises it only
	// when it builds a link, and sends nothing itself.
	Contact      string `json:"contact"`
	ContactName  string `json:"contactName"`
	Regime       Regime `json:"regime"`
	Notes        string `json:"notes"`
	ContractNote string `json:"contractNote"`
}

// codePattern keeps a site code and a unit tag to characters that survive a QR
// payload, a CSV, a filename and a stencil on a cylinder.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$`)

// Validate checks a site before it is saved.
func (s Site) Validate() error {
	if !codePattern.MatchString(s.Code) {
		return fmt.Errorf("site code %q: use 1 to 48 letters, digits, dot, dash or underscore", s.Code)
	}
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("site %s needs a name", s.Code)
	}
	if _, err := ParseRegime(string(s.Regime)); err != nil {
		return fmt.Errorf("site %s: %w", s.Code, err)
	}
	return nil
}

// Unit is one extinguisher on the asset register.
//
// Manufactured and Commissioned are both here and both optional, and the
// difference between them is load-bearing: a unit that has never been serviced
// gets its first due date from whichever of them is recorded, and the verdict
// says which one it used. A unit with neither is reported as having no date to
// compute from — never as being in order.
type Unit struct {
	Tag      string   `json:"tag"`
	SiteCode string   `json:"siteCode"`
	Type     ExtType  `json:"type"`
	Capacity Capacity `json:"capacity"`
	Serial   string   `json:"serial"`
	Maker    string   `json:"maker"`
	// Location is where in the building it hangs: "2nd floor landing, east
	// stairwell". It is what a technician reads to go and find the thing.
	Location     string `json:"location"`
	Manufactured Date   `json:"manufactured"`
	Commissioned Date   `json:"commissioned"`
	Notes        string `json:"notes"`
}

// Validate checks a unit before it is saved. It does not check that the site
// exists — the register does that, because only the register knows.
func (u Unit) Validate() error {
	if !codePattern.MatchString(u.Tag) {
		return fmt.Errorf("asset tag %q: use 1 to 48 letters, digits, dot, dash or underscore", u.Tag)
	}
	if !codePattern.MatchString(u.SiteCode) {
		return fmt.Errorf("unit %s: %q is not a site code", u.Tag, u.SiteCode)
	}
	if _, err := ParseType(string(u.Type)); err != nil {
		return fmt.Errorf("unit %s: %w", u.Tag, err)
	}
	if !u.Capacity.Zero() {
		if _, err := ParseCapUnit(string(u.Capacity.Unit)); err != nil {
			return fmt.Errorf("unit %s: %w", u.Tag, err)
		}
		if u.Capacity.Milli < 0 {
			return fmt.Errorf("unit %s: a capacity cannot be negative", u.Tag)
		}
	}
	if !u.Manufactured.Zero() && !u.Commissioned.Zero() && u.Commissioned.Before(u.Manufactured) {
		return fmt.Errorf("unit %s was commissioned on %s, before it was made on %s", u.Tag, u.Commissioned, u.Manufactured)
	}
	return nil
}

// QRPayload is what the printed tag encodes. It is deliberately not a URL.
//
// This tool runs on one machine, on the loopback address, and makes no outbound
// call: a QR code pointing at a web address would either be dead or point
// somewhere this tool has nothing to do with. The payload is the asset tag
// itself behind a short scheme, so scanning it on any phone shows the tag,
// which is the thing the technician needs to look up.
func (u Unit) QRPayload() string { return QRScheme + u.Tag }

// QRScheme prefixes a payload so a scan is recognisably from this register and
// not a random string.
const QRScheme = "fxq1:"

// TagFromPayload reads an asset tag back out of a scanned payload. A payload
// that is not from this tool is refused loudly rather than being treated as a
// tag that happens not to be on the register.
func TagFromPayload(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, QRScheme) {
		return "", fmt.Errorf("%q is not a tag from this register (it should start %s)", raw, QRScheme)
	}
	tag := strings.TrimPrefix(raw, QRScheme)
	if !codePattern.MatchString(tag) {
		return "", fmt.Errorf("%q does not carry a usable asset tag", raw)
	}
	return tag, nil
}
