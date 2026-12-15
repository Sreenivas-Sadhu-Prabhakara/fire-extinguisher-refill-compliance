package fireext

import (
	"strings"
	"testing"
	"time"
)

// A capacity is taken apart as text and scaled as integers, so it is exact.
// 4.5 kg is 4500 thousandths and never 4499.999...; the boundary of a capacity
// band depends on it.
func TestParseCapacityIsExact(t *testing.T) {
	cases := []struct {
		amount, unit string
		milli        int
		print        string
	}{
		{"4.5", "kg", 4500, "4.5 kg"},
		{"4.50", "kg", 4500, "4.5 kg"},
		{"9", "L", 9000, "9 L"},
		{"0.5", "kg", 500, "0.5 kg"},
		{"1.125", "kg", 1125, "1.125 kg"},
		{"2", "kg", 2000, "2 kg"},
		{"68", "kg", 68000, "68 kg"},
	}
	for _, tc := range cases {
		got, err := ParseCapacity(tc.amount, tc.unit)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.amount, tc.unit, err)
		}
		if got.Milli != tc.milli {
			t.Errorf("%s %s: milli = %d, want %d", tc.amount, tc.unit, got.Milli, tc.milli)
		}
		if got.String() != tc.print {
			t.Errorf("%s %s: prints %q, want %q", tc.amount, tc.unit, got.String(), tc.print)
		}
	}

	// An empty amount is "not recorded", not nought.
	empty, err := ParseCapacity("", "kg")
	if err != nil || !empty.Zero() {
		t.Errorf("empty capacity = %+v, %v", empty, err)
	}
}

func TestParseCapacityRefusesNonsense(t *testing.T) {
	for _, bad := range []string{"4.5.5", "four", "-2", "1e3", "4,5", "1.2345"} {
		if _, err := ParseCapacity(bad, "kg"); err == nil {
			t.Errorf("%q was accepted as a capacity", bad)
		}
	}
	if _, err := ParseCapacity("0", "kg"); err == nil {
		t.Error("a nought-kilogram extinguisher was accepted")
	}
	if _, err := ParseCapacity("4.5", "pounds"); err == nil {
		t.Error("an unknown unit was accepted")
	}
}

// A band written in kilograms must never catch a unit rated in litres, however
// close the numbers look. A 9 L water extinguisher is not a 9 kg powder one.
func TestCapacityBandsDoNotCrossUnits(t *testing.T) {
	kgBand := interval(KindRefill, TypeOther, India, 12, "1", "kg", "9", "kg")
	nineLitres, _ := ParseCapacity("9", "L")
	nineKilos, _ := ParseCapacity("9", "kg")

	if kgBand.Covers(India, TypeOther, KindRefill, nineLitres) {
		t.Fatal("a kilogram band caught a unit rated in litres")
	}
	if !kgBand.Covers(India, TypeOther, KindRefill, nineKilos) {
		t.Fatal("a kilogram band did not catch a unit rated in kilograms")
	}
}

// The band is inclusive at both ends, and a bound of nought means no bound.
func TestCapacityBandBoundaries(t *testing.T) {
	band := interval(KindRefill, TypeDryPowder, India, 12, "2", "kg", "9", "kg")
	for _, tc := range []struct {
		amount string
		in     bool
	}{
		{"1.999", false}, {"2", true}, {"6", true}, {"9", true}, {"9.001", false},
	} {
		rating, _ := ParseCapacity(tc.amount, "kg")
		if got := band.Covers(India, TypeDryPowder, KindRefill, rating); got != tc.in {
			t.Errorf("%s kg in [2, 9] = %v, want %v", tc.amount, got, tc.in)
		}
	}

	open := interval(KindRefill, TypeDryPowder, India, 12)
	anything, _ := ParseCapacity("150", "kg")
	if !open.Covers(India, TypeDryPowder, KindRefill, anything) {
		t.Error("an unbounded line did not cover a large unit")
	}
	if !open.Covers(India, TypeDryPowder, KindRefill, Capacity{}) {
		t.Error("an unbounded line did not cover a unit with no capacity recorded")
	}
	if open.BandLabel() != "any capacity" {
		t.Errorf("band label = %q", open.BandLabel())
	}
}

// A band cannot run from a mass to a volume, and cannot end below where it
// starts.
func TestIntervalBandValidation(t *testing.T) {
	line := interval(KindRefill, TypeOther, India, 12)
	line.CapacityFrom, _ = ParseCapacity("9", "kg")
	line.CapacityTo, _ = ParseCapacity("2", "kg")
	if err := line.Validate(); err == nil || !strings.Contains(err.Error(), "below where it starts") {
		t.Errorf("err = %v", err)
	}
	line.CapacityTo, _ = ParseCapacity("20", "L")
	if err := line.Validate(); err == nil || !strings.Contains(err.Error(), "not the same scale") {
		t.Errorf("err = %v", err)
	}
}

// The printed tag carries the asset tag, not a web address. There is nothing for
// a URL to point at: this tool runs on one machine and calls nothing.
func TestQRPayloadRoundTrip(t *testing.T) {
	u := Unit{Tag: "EXT-0042", SiteCode: "MLA-TOWER-B", Type: TypeCO2}
	payload := u.QRPayload()
	if payload != "fxq1:EXT-0042" {
		t.Fatalf("payload = %q", payload)
	}
	if strings.Contains(payload, "http") {
		t.Fatal("the tag payload is a URL")
	}
	back, err := TagFromPayload(payload)
	if err != nil || back != "EXT-0042" {
		t.Fatalf("round trip = %q, %v", back, err)
	}
	// A scan of something that is not one of our tags is refused loudly rather
	// than looked up as a tag that happens not to be on the register.
	for _, bad := range []string{"EXT-0042", "https://example.test/EXT-0042", "fxq1:", "fxq1:a b"} {
		if _, err := TagFromPayload(bad); err == nil {
			t.Errorf("%q was read as one of our tags", bad)
		}
	}
}

func TestUnitValidation(t *testing.T) {
	cases := []struct {
		name string
		unit Unit
		want string
	}{
		{"no tag", Unit{SiteCode: "S1", Type: TypeCO2}, "asset tag"},
		{"a space in the tag", Unit{Tag: "EXT 1", SiteCode: "S1", Type: TypeCO2}, "asset tag"},
		{"unknown class", Unit{Tag: "EXT-1", SiteCode: "S1", Type: "plasma"}, "class"},
		{"commissioned before made", Unit{
			Tag: "EXT-1", SiteCode: "S1", Type: TypeCO2,
			Manufactured: MustParseDate("2024-01-01"), Commissioned: MustParseDate("2023-01-01"),
		}, "before it was made"},
	}
	for _, tc := range cases {
		err := tc.unit.Validate()
		if err == nil {
			t.Errorf("%s: accepted", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to mention %q", tc.name, err, tc.want)
		}
	}
	ok := Unit{Tag: "EXT-1", SiteCode: "S1", Type: TypeCO2}
	if err := ok.Validate(); err != nil {
		t.Errorf("a plain unit was refused: %v", err)
	}
}

func TestSiteValidation(t *testing.T) {
	if err := (Site{Code: "S1", Regime: India}).Validate(); err == nil {
		t.Error("a site with no name was accepted")
	}
	if err := (Site{Code: "S1", Name: "Tower", Regime: "US"}).Validate(); err == nil {
		t.Error("a site in a regime this tool does not serve was accepted")
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Date arithmetic.
// ─────────────────────────────────────────────────────────────────────────────

func TestParseDateRejectsDaysThatDoNotExist(t *testing.T) {
	for _, bad := range []string{"2026-02-30", "2027-02-29", "2026-13-01", "15/12/2026", "2026-1-1"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("%q was accepted as a date", bad)
		}
	}
	if d, err := ParseDate("  2028-02-29 "); err != nil || d.String() != "2028-02-29" {
		t.Errorf("a real leap day was refused: %v", err)
	}
	if d, err := ParseDate(""); err != nil || !d.Zero() {
		t.Errorf("an empty date = %+v, %v", d, err)
	}
}

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	cases := []struct {
		from   string
		months int
		want   string
	}{
		{"2026-01-31", 1, "2026-02-28"},
		{"2028-01-31", 1, "2028-02-29"},
		{"2026-03-31", -1, "2026-02-28"},
		{"2026-12-15", 12, "2027-12-15"},
		{"2026-12-15", -24, "2024-12-15"},
		{"2026-08-31", 6, "2027-02-28"},
	}
	for _, tc := range cases {
		if got := AddMonths(MustParseDate(tc.from), tc.months); got.String() != tc.want {
			t.Errorf("%s + %d months = %s, want %s", tc.from, tc.months, got, tc.want)
		}
	}
	if got := AddMonths(Date{}, 12); !got.Zero() {
		t.Error("adding months to a date nobody recorded invented one")
	}
}

func TestDaysBetweenAcrossALeapYear(t *testing.T) {
	if got := DaysBetween(MustParseDate("2028-02-28"), MustParseDate("2028-03-01")); got != 2 {
		t.Errorf("across 29 February 2028 = %d days, want 2", got)
	}
	if got := DaysBetween(MustParseDate("2027-02-28"), MustParseDate("2027-03-01")); got != 1 {
		t.Errorf("across February 2027 = %d days, want 1", got)
	}
	if got := DaysBetween(MustParseDate("2026-12-15"), MustParseDate("2026-12-14")); got != -1 {
		t.Errorf("backwards = %d, want -1", got)
	}
	if got := DaysBetween(Date{}, MustParseDate("2026-12-15")); got != 0 {
		t.Errorf("from a date nobody recorded = %d", got)
	}
}

// The zero date survives a trip through JSON as an empty string, not as a date
// in the year nought that a date input would silently drop.
func TestDateJSONRoundTrip(t *testing.T) {
	type holder struct {
		D Date `json:"d"`
	}
	raw, err := (holder{}).D.MarshalJSON()
	if err != nil || string(raw) != `""` {
		t.Fatalf("zero date marshals to %s, %v", raw, err)
	}
	var d Date
	if err := d.UnmarshalJSON([]byte(`"2026-12-15"`)); err != nil || d.String() != "2026-12-15" {
		t.Fatalf("d = %s, %v", d, err)
	}
	// The object shape an older build wrote.
	if err := d.UnmarshalJSON([]byte(`{"year":2026,"month":3,"day":14}`)); err != nil || d.String() != "2026-03-14" {
		t.Fatalf("old shape = %s, %v", d, err)
	}
	if err := d.UnmarshalJSON([]byte(`"2026-02-30"`)); err == nil {
		t.Fatal("an impossible date came in through JSON")
	}
}

func TestTodayIsAPlainDay(t *testing.T) {
	now := time.Now()
	today := Today()
	if today.Year != now.Year() || today.Month != now.Month() || today.Day != now.Day() {
		t.Fatalf("Today() = %s", today)
	}
}
