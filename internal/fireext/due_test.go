package fireext

import (
	"strings"
	"testing"
	"time"
)

// recordedAt is a fixed clock for entries built directly in a test, so the
// recording timestamp never moves under the assertions.
var recordedAt = time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)

func unit(tag string, t ExtType, capacity string, capUnit string) Unit {
	rating, err := ParseCapacity(capacity, capUnit)
	if err != nil {
		panic(err)
	}
	return Unit{Tag: tag, SiteCode: "S1", Type: t, Capacity: rating}
}

func interval(kind ServiceKind, t ExtType, regime Regime, months int, band ...string) Interval {
	line := Interval{
		Regime: regime, Type: t, Kind: kind, Months: months,
		Standard: "the standard the contractor works to", Edition: "2024 revision",
		Clause: "table 2",
	}
	if len(band) == 2 {
		line.CapacityFrom, _ = ParseCapacity(band[0], band[1])
	}
	if len(band) == 4 {
		line.CapacityFrom, _ = ParseCapacity(band[0], band[1])
		line.CapacityTo, _ = ParseCapacity(band[2], band[3])
	}
	line.ID = line.Key()
	return line
}

func confirmed(line Interval) Interval {
	line.Confirmed = true
	line.ConfirmedBy = "A. Technician"
	line.ConfirmedOn = MustParseDate("2026-01-05")
	return line
}

func entry(tag string, kind ServiceKind, on string) ServiceEntry {
	return ServiceEntry{
		ID: "e-" + tag + "-" + string(kind) + "-" + on, Tag: tag, Kind: kind,
		ServicedOn: MustParseDate(on), RecordedAt: recordedAt,
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// The single most important behaviour in this tool.
// ─────────────────────────────────────────────────────────────────────────────

// An extinguisher with no interval configured must read "no interval set". It
// must never read as though it is not due, and nothing in its verdict may be
// readable as a clean bill of health — a silent "not due" on an untested CO2
// cylinder is exactly the liability this tool exists to stop a contractor
// carrying.
func TestNoIntervalConfiguredNeverReadsAsNotDue(t *testing.T) {
	co2 := unit("EXT-1", TypeCO2, "4.5", "kg")
	co2.Commissioned = MustParseDate("2015-01-01") // old, and never tested
	asOf := MustParseDate("2026-12-15")

	for _, kind := range IntervalKinds() {
		v := DueVerdict(co2, India, kind, nil, nil, asOf, DefaultLeadDays)

		if v.State != StateNoInterval {
			t.Fatalf("%s: state = %q, want %q", kind, v.State, StateNoInterval)
		}
		if v.Label != "no interval set" {
			t.Errorf("%s: label = %q, want exactly \"no interval set\"", kind, v.Label)
		}
		if !v.DueOn.Zero() || v.DaysLeft != 0 || v.DaysOverdue != 0 {
			t.Errorf("%s: carries a due date it cannot have: %+v", kind, v)
		}
		if v.Configured() {
			t.Errorf("%s: counts as configured", kind)
		}
		if !v.NeedsAction() {
			t.Errorf("%s: an unanswerable pressure vessel is work and must need action", kind)
		}
		if v.Colour == "green" {
			t.Errorf("%s: colour is green", kind)
		}

		// No phrasing anywhere in the verdict may read as reassurance.
		whole := strings.ToLower(v.Label + " " + v.Problem + " " + v.Rule)
		for _, forbidden := range []string{"not due", "no action", "up to date", "compliant", "all clear", "in order", "nothing due"} {
			if strings.Contains(whole, forbidden) {
				t.Errorf("%s: verdict contains %q, which reads as a pass: %q", kind, forbidden, whole)
			}
		}
		// And it must say what to do about it.
		if !strings.Contains(v.Problem, "cannot say") || !strings.Contains(v.Problem, "Interval table") {
			t.Errorf("%s: problem does not say what is missing or where to fix it: %q", kind, v.Problem)
		}
	}
}

// The same unit with no capacity recorded cannot match a banded line either, and
// the problem has to say so rather than leaving the operator looking for a line
// that is already there.
func TestNoIntervalNamesMissingCapacity(t *testing.T) {
	bare := Unit{Tag: "EXT-2", SiteCode: "S1", Type: TypeDryPowder}
	table := []Interval{interval(KindRefill, TypeDryPowder, India, 12, "1", "kg", "9", "kg")}
	v := DueVerdict(bare, India, KindRefill, table, nil, MustParseDate("2026-12-15"), DefaultLeadDays)
	if v.State != StateNoInterval {
		t.Fatalf("state = %q", v.State)
	}
	if !strings.Contains(v.Problem, "no capacity recorded") {
		t.Errorf("problem does not mention the missing capacity: %q", v.Problem)
	}
}

// An interval written for one regime must never be applied to a site in the
// other. The two markets are not the same regime and a figure read out of an
// Indian standard has no business measuring a building in Manila.
func TestIntervalDoesNotCrossRegimes(t *testing.T) {
	table := []Interval{interval(KindRefill, TypeCO2, India, 12)}
	u := unit("EXT-3", TypeCO2, "4.5", "kg")
	u.Commissioned = MustParseDate("2020-01-01")

	if v := DueVerdict(u, India, KindRefill, table, nil, MustParseDate("2026-12-15"), DefaultLeadDays); v.State == StateNoInterval {
		t.Fatal("the Indian line did not apply to the Indian site")
	}
	v := DueVerdict(u, Philippines, KindRefill, table, nil, MustParseDate("2026-12-15"), DefaultLeadDays)
	if v.State != StateNoInterval {
		t.Fatalf("an Indian interval was applied to a Philippine site: %q", v.State)
	}
	if !strings.Contains(v.Problem, "in the Philippines") {
		t.Errorf("problem does not name the regime: %q", v.Problem)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// The date arithmetic.
// ─────────────────────────────────────────────────────────────────────────────

func TestDueFromLastServicePlusInterval(t *testing.T) {
	u := unit("EXT-10", TypeDryPowder, "6", "kg")
	u.Commissioned = MustParseDate("2019-04-01")
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, India, 12))}
	entries := []ServiceEntry{entry("EXT-10", KindRefill, "2026-03-14")}

	v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)

	if v.State != StateCurrent {
		t.Fatalf("state = %q (%s)", v.State, v.Label)
	}
	if got := v.DueOn.String(); got != "2027-03-14" {
		t.Errorf("due on %s, want 2027-03-14", got)
	}
	if v.Basis != BasisLastService || v.BasisDate.String() != "2026-03-14" {
		t.Errorf("basis = %s on %s, want the last refill", v.Basis, v.BasisDate)
	}
	if v.DaysLeft != DaysBetween(MustParseDate("2026-12-15"), MustParseDate("2027-03-14")) {
		t.Errorf("daysLeft = %d", v.DaysLeft)
	}
	// Every verdict names the interval, its source and the date it was computed
	// from, in one sentence that can be read off a printed report.
	for _, want := range []string{"12 months", "the refill recorded on 2026-03-14", "2027-03-14", "the standard the contractor works to", "2024 revision", "table 2"} {
		if !strings.Contains(v.Rule, want) {
			t.Errorf("rule does not name %q: %q", want, v.Rule)
		}
	}
}

// A unit that has never been serviced is due from its commissioning date, and
// the verdict says which date that is and that the unit has never been done.
func TestNeverServicedDueFromCommissioning(t *testing.T) {
	u := unit("EXT-11", TypeCO2, "4.5", "kg")
	u.Manufactured = MustParseDate("2020-06-01")
	u.Commissioned = MustParseDate("2020-09-15")
	table := []Interval{confirmed(interval(KindHydro, TypeCO2, India, 60))}

	v := DueVerdict(u, India, KindHydro, table, nil, MustParseDate("2026-12-15"), 30)

	if v.Basis != BasisCommissioned {
		t.Fatalf("basis = %s, want commissioning (it is recorded and is later than manufacture)", v.Basis)
	}
	if got := v.DueOn.String(); got != "2025-09-15" {
		t.Errorf("due on %s, want 2025-09-15", got)
	}
	if v.State != StateOverdue {
		t.Fatalf("state = %q", v.State)
	}
	if !strings.Contains(v.BasisLabel, "never pressure-tested") {
		t.Errorf("basis label does not say the unit has never been tested: %q", v.BasisLabel)
	}
}

// With no commissioning date, manufacture is used, and the verdict says that
// too — the operator has to be able to see which of the two dates their due date
// rests on.
func TestNeverServicedFallsBackToManufacture(t *testing.T) {
	u := unit("EXT-12", TypeCO2, "4.5", "kg")
	u.Manufactured = MustParseDate("2021-02-28")
	table := []Interval{confirmed(interval(KindHydro, TypeCO2, Philippines, 60))}

	v := DueVerdict(u, Philippines, KindHydro, table, nil, MustParseDate("2026-01-01"), 30)

	if v.Basis != BasisManufactured || v.BasisDate.String() != "2021-02-28" {
		t.Fatalf("basis = %s on %s", v.Basis, v.BasisDate)
	}
	if got := v.DueOn.String(); got != "2026-02-28" {
		t.Errorf("due on %s, want 2026-02-28", got)
	}
	if !strings.Contains(v.BasisLabel, "no commissioning date recorded") {
		t.Errorf("basis label does not admit the fallback: %q", v.BasisLabel)
	}
}

// Neither date, never serviced: there is an interval but nothing to count it
// from. That is its own answer and is emphatically not "not due".
func TestNeverServicedWithNoDatesAtAll(t *testing.T) {
	u := unit("EXT-13", TypeFoam, "9", "L")
	table := []Interval{confirmed(interval(KindRefill, TypeFoam, India, 12))}

	v := DueVerdict(u, India, KindRefill, table, nil, MustParseDate("2026-12-15"), 30)

	if v.State != StateNoBasis {
		t.Fatalf("state = %q, want %q", v.State, StateNoBasis)
	}
	if v.Label != "no date to compute from" {
		t.Errorf("label = %q", v.Label)
	}
	if !v.DueOn.Zero() || v.Configured() {
		t.Errorf("a verdict with no basis carries a due date: %+v", v)
	}
	if !strings.Contains(v.Problem, "not a clean result for this unit") {
		t.Errorf("problem does not rule out the reassuring reading: %q", v.Problem)
	}
	// It still names the interval it would have used, so the operator can see
	// the table is fine and the asset record is not.
	if v.IntervalMonths != 12 || v.Standard == "" {
		t.Errorf("the interval it found is not carried through: %+v", v)
	}
}

// A unit serviced before it was due has its next due date pulled forward. That
// surprises an operator working to a yearly calendar, so the verdict says it.
func TestServicedEarlyPullsTheNextOneForward(t *testing.T) {
	u := unit("EXT-14", TypeDryPowder, "6", "kg")
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, India, 12))}
	entries := []ServiceEntry{
		entry("EXT-14", KindRefill, "2025-03-01"),
		entry("EXT-14", KindRefill, "2026-01-20"), // 40 days early
	}

	v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-06-01"), 30)

	if got := v.DueOn.String(); got != "2027-01-20" {
		t.Fatalf("due on %s, want 2027-01-20 — counted from the actual service, not the anniversary", got)
	}
	if v.EarlyByDays != 40 {
		t.Errorf("earlyByDays = %d, want 40", v.EarlyByDays)
	}
	if !strings.Contains(v.Rule, "40 days early") {
		t.Errorf("rule does not mention the early service: %q", v.Rule)
	}
}

// An overdue unit reads overdue with the number of days. It must never read
// "0 days left", which is the phrasing a technician glances at and discounts.
func TestOverdueNamesTheDaysAndNeverReadsZeroDaysLeft(t *testing.T) {
	u := unit("EXT-15", TypeWater, "9", "L")
	table := []Interval{confirmed(interval(KindRefill, TypeWater, Philippines, 12))}
	entries := []ServiceEntry{entry("EXT-15", KindRefill, "2025-06-01")}

	v := DueVerdict(u, Philippines, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)

	if v.State != StateOverdue {
		t.Fatalf("state = %q", v.State)
	}
	want := DaysBetween(MustParseDate("2026-06-01"), MustParseDate("2026-12-15"))
	if v.DaysOverdue != want {
		t.Errorf("daysOverdue = %d, want %d", v.DaysOverdue, want)
	}
	if v.DaysLeft != -want {
		t.Errorf("daysLeft = %d, want %d", v.DaysLeft, -want)
	}
	if v.Label != "overdue by 197 days" {
		t.Errorf("label = %q, want \"overdue by 197 days\"", v.Label)
	}
	for _, forbidden := range []string{"0 days", "nought days", "days left"} {
		if strings.Contains(v.Label, forbidden) {
			t.Errorf("label contains %q: %q", forbidden, v.Label)
		}
	}
}

// One day overdue reads "overdue by 1 day", not "1 days".
func TestOverdueByOneDay(t *testing.T) {
	u := unit("EXT-16", TypeWater, "9", "L")
	table := []Interval{confirmed(interval(KindRefill, TypeWater, India, 12))}
	entries := []ServiceEntry{entry("EXT-16", KindRefill, "2025-12-14")}

	v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)
	if v.Label != "overdue by 1 day" {
		t.Fatalf("label = %q", v.Label)
	}
}

// On the due date itself the unit is due today: nought days left, amber, and a
// wording that cannot be mistaken for either "in order" or "overdue".
func TestDueTodayIsItsOwnWording(t *testing.T) {
	u := unit("EXT-17", TypeDryPowder, "2", "kg")
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, India, 12))}
	entries := []ServiceEntry{entry("EXT-17", KindRefill, "2025-12-15")}

	v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)
	if v.State != StateDueSoon || v.Label != "due today" || v.DaysLeft != 0 {
		t.Fatalf("state %q label %q daysLeft %d", v.State, v.Label, v.DaysLeft)
	}
	if v.DaysOverdue != 0 {
		t.Errorf("daysOverdue = %d on the due date itself", v.DaysOverdue)
	}
}

// The amber window boundary is inclusive, and one day past it is green.
func TestLeadWindowBoundary(t *testing.T) {
	u := unit("EXT-18", TypeDryPowder, "2", "kg")
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, India, 12))}
	entries := []ServiceEntry{entry("EXT-18", KindRefill, "2026-01-14")}
	due := MustParseDate("2027-01-14")

	cases := []struct {
		asOf  Date
		state State
	}{
		{AddDays(due, -31), StateCurrent},
		{AddDays(due, -30), StateDueSoon},
		{AddDays(due, -1), StateDueSoon},
		{due, StateDueSoon},
		{AddDays(due, 1), StateOverdue},
	}
	for _, tc := range cases {
		v := DueVerdict(u, India, KindRefill, table, entries, tc.asOf, 30)
		if v.State != tc.state {
			t.Errorf("as at %s: state %q, want %q (%s)", tc.asOf, v.State, tc.state, v.Label)
		}
	}
}

// A pressure test can be overdue while the refill is current. The two tracks are
// independent and a unit is counted under the worse of them.
func TestHydroOverdueWhileRefillCurrent(t *testing.T) {
	u := unit("EXT-19", TypeCO2, "4.5", "kg")
	u.Commissioned = MustParseDate("2014-01-10")
	table := []Interval{
		confirmed(interval(KindRefill, TypeCO2, India, 12)),
		confirmed(interval(KindHydro, TypeCO2, India, 60)),
	}
	entries := []ServiceEntry{
		entry("EXT-19", KindRefill, "2026-10-01"),
		entry("EXT-19", KindHydro, "2019-05-20"),
	}
	site := Site{Code: "S1", Name: "Tower B", Regime: India}

	row := RowFor(u, site, table, entries, MustParseDate("2026-12-15"), 30)

	if row.Refill.State != StateCurrent {
		t.Fatalf("refill state = %q (%s)", row.Refill.State, row.Refill.Label)
	}
	if row.Hydro.State != StateOverdue {
		t.Fatalf("hydro state = %q (%s)", row.Hydro.State, row.Hydro.Label)
	}
	if row.Worst.Kind != KindHydro {
		t.Fatalf("the unit is counted under %s, not the overdue pressure test", row.Worst.Kind)
	}
	if got := row.Hydro.DueOn.String(); got != "2024-05-20" {
		t.Errorf("hydro due on %s, want 2024-05-20", got)
	}
}

// Overlapping interval lines are a mistake in the operator's table, and the tool
// refuses to pick one rather than silently resolving it by order.
func TestOverlappingIntervalsAreAmbiguousNotResolved(t *testing.T) {
	table := []Interval{
		confirmed(interval(KindRefill, TypeDryPowder, India, 12, "1", "kg", "9", "kg")),
		confirmed(interval(KindRefill, TypeDryPowder, India, 24, "4.5", "kg")),
	}
	u := unit("EXT-20", TypeDryPowder, "6", "kg")
	u.Commissioned = MustParseDate("2024-01-01")

	v := DueVerdict(u, India, KindRefill, table, nil, MustParseDate("2026-12-15"), 30)

	if v.State != StateAmbiguous {
		t.Fatalf("state = %q, want %q", v.State, StateAmbiguous)
	}
	if len(v.Candidates) != 2 {
		t.Fatalf("candidates = %v", v.Candidates)
	}
	if v.Configured() {
		t.Error("an ambiguous verdict counts as configured")
	}
	if !v.DueOn.Zero() {
		t.Errorf("an ambiguous verdict carries a due date: %s", v.DueOn)
	}
	if !strings.Contains(v.Problem, "will not pick one") {
		t.Errorf("problem does not refuse to choose: %q", v.Problem)
	}
}

// A withdrawn unit stops being tracked, and a later return puts it back.
func TestWithdrawnAndReturned(t *testing.T) {
	u := unit("EXT-21", TypeWater, "9", "L")
	table := []Interval{confirmed(interval(KindRefill, TypeWater, India, 12))}
	withdrawn := []ServiceEntry{
		entry("EXT-21", KindRefill, "2024-01-01"),
		entry("EXT-21", KindWithdrawn, "2026-02-01"),
	}
	v := DueVerdict(u, India, KindRefill, table, withdrawn, MustParseDate("2026-12-15"), 30)
	if v.State != StateWithdrawn {
		t.Fatalf("state = %q", v.State)
	}
	if v.NeedsAction() {
		t.Error("a withdrawn unit should not be nagged about")
	}

	returned := append(withdrawn, entry("EXT-21", KindReturned, "2026-06-01"))
	back := DueVerdict(u, India, KindRefill, table, returned, MustParseDate("2026-12-15"), 30)
	if back.State != StateOverdue {
		t.Fatalf("after returning to service, state = %q (%s)", back.State, back.Label)
	}
}

// A discharged unit is not cover whatever its refill date says, and a refill
// after the discharge puts it back.
func TestDischargedIsNotCover(t *testing.T) {
	u := unit("EXT-22", TypeDryPowder, "6", "kg")
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, Philippines, 12))}
	entries := []ServiceEntry{
		entry("EXT-22", KindRefill, "2026-11-01"), // refill is current
		entry("EXT-22", KindDischarged, "2026-12-02"),
	}

	v := DueVerdict(u, Philippines, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)
	if v.State != StateDischarged {
		t.Fatalf("state = %q (%s)", v.State, v.Label)
	}
	if !strings.Contains(v.Label, "not cover") {
		t.Errorf("label = %q", v.Label)
	}
	// The due date is still on the record: both facts are needed.
	if got := v.DueOn.String(); got != "2027-11-01" {
		t.Errorf("due on %s, want the refill date to still be carried", got)
	}

	recharged := append(entries, entry("EXT-22", KindRefill, "2026-12-03"))
	after := DueVerdict(u, Philippines, KindRefill, table, recharged, MustParseDate("2026-12-15"), 30)
	if after.State != StateCurrent {
		t.Fatalf("after recharge, state = %q (%s)", after.State, after.Label)
	}
}

// An unconfirmed interval is carried through the verdict as unverified and says
// so in the rule, so nobody reads a due date off the screen as settled when
// nobody has checked the figure behind it.
func TestUnverifiedIntervalIsCarriedThrough(t *testing.T) {
	u := unit("EXT-23", TypeCleanAgent, "5", "kg")
	table := []Interval{interval(KindRefill, TypeCleanAgent, India, 12)} // not confirmed
	entries := []ServiceEntry{entry("EXT-23", KindRefill, "2026-06-01")}

	v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)
	if !v.Unverified {
		t.Fatal("verdict is not marked unverified")
	}
	if !strings.Contains(v.Rule, "UNVERIFIED") {
		t.Errorf("rule does not say so: %q", v.Rule)
	}

	table[0] = confirmed(table[0])
	after := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-12-15"), 30)
	if after.Unverified {
		t.Fatal("still unverified after confirming")
	}
	if !strings.Contains(after.Rule, "confirmed by A. Technician") {
		t.Errorf("rule does not name who confirmed it: %q", after.Rule)
	}
}

// A month-end service date lands on the end of the target month rather than
// overflowing it, and February in a leap year is 29 days.
func TestMonthEndAndLeapYear(t *testing.T) {
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, India, 12))}
	cases := []struct{ serviced, due string }{
		{"2027-01-31", "2028-01-31"},
		{"2026-02-28", "2027-02-28"},
		{"2028-02-29", "2029-02-28"}, // no 29th in 2029, so it clamps back
	}
	for _, tc := range cases {
		u := unit("EXT-24", TypeDryPowder, "6", "kg")
		entries := []ServiceEntry{entry("EXT-24", KindRefill, tc.serviced)}
		v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate(tc.serviced), 30)
		if got := v.DueOn.String(); got != tc.due {
			t.Errorf("serviced %s: due %s, want %s", tc.serviced, got, tc.due)
		}
	}

	// A one-month interval from the 31st clamps to the end of February.
	short := []Interval{confirmed(interval(KindHydro, TypeOther, India, 1))}
	u := unit("EXT-25", TypeOther, "1", "kg")
	entries := []ServiceEntry{entry("EXT-25", KindHydro, "2028-01-31")}
	v := DueVerdict(u, India, KindHydro, short, entries, MustParseDate("2028-02-01"), 30)
	if got := v.DueOn.String(); got != "2028-02-29" {
		t.Errorf("due %s, want 2028-02-29", got)
	}
}

// A correction changes the due date, because the due date is derived from the
// standing entries every time rather than stored anywhere.
func TestCorrectionMovesTheDueDate(t *testing.T) {
	u := unit("EXT-26", TypeFoam, "9", "L")
	table := []Interval{confirmed(interval(KindRefill, TypeFoam, India, 12))}
	wrong := entry("EXT-26", KindRefill, "2026-03-01")

	before := DueVerdict(u, India, KindRefill, table, []ServiceEntry{wrong}, MustParseDate("2026-12-15"), 30)
	if before.DueOn.String() != "2027-03-01" {
		t.Fatalf("before the correction, due %s", before.DueOn)
	}

	right := entry("EXT-26", KindRefill, "2025-03-01")
	right.Supersedes = wrong.ID
	corrected := wrong
	corrected.SupersededBy = right.ID
	after := DueVerdict(u, India, KindRefill, table, []ServiceEntry{corrected, right}, MustParseDate("2026-12-15"), 30)
	if after.DueOn.String() != "2026-03-01" {
		t.Fatalf("after the correction, due %s, want 2026-03-01", after.DueOn)
	}
	if after.State != StateOverdue {
		t.Errorf("after the correction, state = %q", after.State)
	}
}

// A ridiculous lead setting cannot make the whole register amber for ever.
func TestLeadDaysClamped(t *testing.T) {
	u := unit("EXT-27", TypeDryPowder, "6", "kg")
	table := []Interval{confirmed(interval(KindRefill, TypeDryPowder, India, 120))}
	entries := []ServiceEntry{entry("EXT-27", KindRefill, "2026-01-01")}

	v := DueVerdict(u, India, KindRefill, table, entries, MustParseDate("2026-12-15"), 99999)
	if v.DaysLeft <= MaxLeadDays {
		t.Fatalf("the test unit is only %d days out; it cannot prove the clamp", v.DaysLeft)
	}
	if v.State != StateCurrent {
		t.Fatalf("state = %q: a lead of 99999 days was not clamped to %d and has turned a unit due in %d days amber",
			v.State, MaxLeadDays, v.DaysLeft)
	}
}
