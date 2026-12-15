package fireext

import (
	"strings"
	"testing"
	"time"
)

// testRegister is a register on a fixed clock, so the recording timestamps in
// the tests are the ones the assertions expect.
func testRegister(t *testing.T, now string) *Register {
	t.Helper()
	at, err := time.Parse(time.RFC3339, now)
	if err != nil {
		t.Fatal(err)
	}
	r := New()
	r.Clock = func() time.Time { return at }
	return r
}

func addSite(t *testing.T, r *Register, code string, regime Regime) Site {
	t.Helper()
	site, err := r.PutSite(Site{Code: code, Name: code + " building", Client: "A Client Pte", Regime: regime, Contact: "+91 98765 43210"})
	if err != nil {
		t.Fatal(err)
	}
	return site
}

func addUnit(t *testing.T, r *Register, tag, site string, kind ExtType, amount, capUnit string) Unit {
	t.Helper()
	rating, err := ParseCapacity(amount, capUnit)
	if err != nil {
		t.Fatal(err)
	}
	u, err := r.PutUnit(Unit{Tag: tag, SiteCode: site, Type: kind, Capacity: rating, Location: "ground floor lobby"})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// ─────────────────────────────────────────────────────────────────────────────
// The service history is evidence: append only.
// ─────────────────────────────────────────────────────────────────────────────

// There is no method on Register that edits or deletes an entry, and the
// recording timestamp is taken from the clock and never from the caller. An
// entry asserting old work and recorded today says exactly that.
func TestAppendSetsRecordingTimeFromTheClockNotTheCaller(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")

	// A caller trying to dictate the id, sequence and recording time.
	saved, err := r.Append(ServiceEntry{
		ID: "forged", Seq: 999, Tag: "EXT-1", Kind: KindRefill,
		ServicedOn: MustParseDate("2026-03-14"),
		RecordedAt: time.Date(2026, time.March, 14, 9, 0, 0, 0, time.UTC),
		Technician: "R. Kumar", Reference: "JOB-2219",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "forged" || saved.Seq == 999 {
		t.Fatalf("the caller set the id or sequence: %+v", saved)
	}
	if !saved.RecordedAt.Equal(time.Date(2026, time.December, 15, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("recordedAt = %s, want this machine's clock", saved.RecordedAt)
	}
	if saved.ServicedOn.String() != "2026-03-14" {
		t.Fatalf("the asserted service date was not kept: %s", saved.ServicedOn)
	}
	// 276 days between the asserted work and the record, and the tool prints it.
	if got := saved.RecordingGapDays(); got != 276 {
		t.Errorf("recording gap = %d days, want 276", got)
	}
	if note := saved.RecordingNote(); !strings.Contains(note, "276 days after the asserted service date") {
		t.Errorf("recording note = %q", note)
	}
}

// A service cannot be recorded as having happened on a day that has not arrived.
func TestAppendRefusesAFutureServiceDate(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")

	_, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-12-16")})
	if err == nil {
		t.Fatal("a service dated tomorrow was accepted")
	}
	if !strings.Contains(err.Error(), "in the future") {
		t.Errorf("err = %v", err)
	}
	// Today is fine.
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-12-15")}); err != nil {
		t.Fatalf("a service done today was refused: %v", err)
	}
}

// A correction is a new entry naming the one it supersedes. Both stay in the
// history for ever and the superseded one is visibly marked.
func TestCorrectionIsAnAppendedEntryAndBothSurvive(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")

	first, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-03-14"), Reference: "JOB-2219"})
	if err != nil {
		t.Fatal(err)
	}
	fix, err := r.Append(ServiceEntry{
		Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-04-14"),
		Supersedes: first.ID, Notes: "the job card was read as March; it was April",
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(r.Services) != 2 {
		t.Fatalf("history has %d entries, want both", len(r.Services))
	}
	original, _ := r.FindEntry(first.ID)
	if original.SupersededBy != fix.ID {
		t.Errorf("the original is not marked superseded: %+v", original)
	}
	if original.ServicedOn.String() != "2026-03-14" {
		t.Errorf("the original's asserted date was changed to %s", original.ServicedOn)
	}
	if standing := Effective(r.EntriesFor("EXT-1")); len(standing) != 1 || standing[0].ID != fix.ID {
		t.Errorf("standing entries = %+v", standing)
	}

	// Correcting an already-corrected entry is refused, so the chain stays
	// readable rather than branching.
	_, err = r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-05-14"), Supersedes: first.ID})
	if err == nil || !strings.Contains(err.Error(), "already been corrected") {
		t.Fatalf("err = %v", err)
	}
	// Correcting the correction is allowed.
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-05-14"), Supersedes: fix.ID}); err != nil {
		t.Fatalf("correcting the correction was refused: %v", err)
	}
}

// A void says the entry it supersedes records work that was not done. It carries
// no service date of its own, and it takes the entry out of the arithmetic
// without taking it out of the record.
func TestVoidRemovesAnEntryFromTheArithmeticOnly(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")
	if _, err := r.PutInterval(interval(KindRefill, TypeDryPowder, India, 12)); err != nil {
		t.Fatal(err)
	}

	wrong, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-11-01")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindVoid, Supersedes: wrong.ID, Notes: "wrong cylinder; this was EXT-2"}); err != nil {
		t.Fatal(err)
	}
	if len(r.Services) != 2 {
		t.Fatalf("the voided entry was removed from the history")
	}
	if standing := Effective(r.EntriesFor("EXT-1")); len(standing) != 0 {
		t.Fatalf("standing entries after the void = %+v", standing)
	}
	// With nothing standing and no dates on the asset, the unit now reads "no
	// date to compute from" rather than quietly keeping the voided refill.
	unit, _ := r.FindUnit("EXT-1")
	row := r.Row(unit, MustParseDate("2026-12-15"))
	if row.Refill.State != StateNoBasis {
		t.Errorf("refill state after the void = %q (%s)", row.Refill.State, row.Refill.Label)
	}

	// A void with no target, or with a service date, is refused.
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindVoid}); err == nil {
		t.Error("a void naming nothing was accepted")
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindVoid, Supersedes: wrong.ID, ServicedOn: MustParseDate("2026-01-01")}); err == nil {
		t.Error("a void carrying a service date was accepted")
	}
}

// A correction has to be against the same unit, and an entry has to be about a
// unit that exists.
func TestAppendRefusesStrayEntries(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")
	addUnit(t, r, "EXT-2", "S1", TypeDryPowder, "6", "kg")
	first, _ := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-01-01")})

	if _, err := r.Append(ServiceEntry{Tag: "EXT-99", Kind: KindRefill, ServicedOn: MustParseDate("2026-01-01")}); err == nil {
		t.Error("an entry against a unit that is not on the register was accepted")
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-2", Kind: KindRefill, ServicedOn: MustParseDate("2026-02-01"), Supersedes: first.ID}); err == nil {
		t.Error("a correction crossed from one unit to another")
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-02-01"), Supersedes: "e-999999"}); err == nil {
		t.Error("a correction against an entry that does not exist was accepted")
	}
}

// A service cannot predate the cylinder.
func TestAppendRefusesServiceBeforeManufacture(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	u := addUnit(t, r, "EXT-1", "S1", TypeCO2, "4.5", "kg")
	u.Manufactured = MustParseDate("2022-05-01")
	if _, err := r.PutUnit(u); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2021-01-01")}); err == nil {
		t.Fatal("a refill before the cylinder was made was accepted")
	}
}

// A unit with history can never be deleted — deleting it would delete the
// evidence. It is withdrawn instead, which keeps everything.
func TestUnitWithHistoryCannotBeDeleted(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")
	addUnit(t, r, "EXT-2", "S1", TypeDryPowder, "6", "kg")

	// A typo with no history can go.
	if err := r.RemoveUnit("EXT-2"); err != nil {
		t.Fatalf("a unit with no history could not be removed: %v", err)
	}
	if _, err := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindInspect, ServicedOn: MustParseDate("2026-06-01")}); err != nil {
		t.Fatal(err)
	}
	err := r.RemoveUnit("EXT-1")
	if err == nil {
		t.Fatal("a unit with service history was deleted")
	}
	if !strings.Contains(err.Error(), "withdrawn from service") {
		t.Errorf("the error does not point at the withdrawal route: %v", err)
	}
}

// Reloading a hand-edited file re-derives the superseded links from the
// corrections themselves rather than trusting the file, and pushes the sequence
// counter past every id in use so no id is ever reissued.
func TestNormaliseRederivesTheCorrectionLinks(t *testing.T) {
	r := New()
	r.Services = []ServiceEntry{
		{ID: "e-000001", Seq: 1, Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-01-01"), SupersededBy: "e-000099"},
		{ID: "e-000002", Seq: 2, Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-02-01"), Supersedes: "e-000001"},
	}
	r.NextSeq = 1
	r.Normalise()

	first, _ := r.FindEntry("e-000001")
	if first.SupersededBy != "e-000002" {
		t.Errorf("the hand-edited link was trusted: %q", first.SupersededBy)
	}
	if r.NextSeq != 3 {
		t.Errorf("nextSeq = %d, want past every sequence in the file", r.NextSeq)
	}
	if r.Settings.LeadDays != DefaultLeadDays {
		t.Errorf("leadDays = %d", r.Settings.LeadDays)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// The interval table.
// ─────────────────────────────────────────────────────────────────────────────

// A fresh register has no intervals in it. Not one, and not an example.
func TestNewRegisterShipsNoIntervals(t *testing.T) {
	r := New()
	if len(r.Intervals) != 0 {
		t.Fatalf("a new register carries %d interval lines; it must carry none", len(r.Intervals))
	}
	if len(r.Sites) != 0 || len(r.Units) != 0 || len(r.Services) != 0 {
		t.Error("a new register is not empty")
	}
}

// Saving an interval cannot confirm it. Confirming is a separate, named act.
func TestSavingAnIntervalCannotConfirmIt(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	line := interval(KindRefill, TypeCO2, India, 60)
	line.Confirmed = true
	line.ConfirmedBy = "nobody"

	saved, err := r.PutInterval(line)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Confirmed || saved.ConfirmedBy != "" {
		t.Fatalf("a save confirmed the figure: %+v", saved)
	}
	if saved.NotedOn.String() != "2026-12-15" {
		t.Errorf("notedOn = %s", saved.NotedOn)
	}
	if len(r.UnverifiedIntervals()) != 1 {
		t.Error("the new line is not counted as unverified")
	}

	if _, err := r.ConfirmInterval(saved.ID, "   "); err == nil {
		t.Error("an interval was confirmed by nobody")
	}
	done, err := r.ConfirmInterval(saved.ID, "R. Kumar")
	if err != nil {
		t.Fatal(err)
	}
	if !done.Confirmed || done.ConfirmedBy != "R. Kumar" || done.ConfirmedOn.String() != "2026-12-15" {
		t.Fatalf("confirm did not record who and when: %+v", done)
	}
	if len(r.UnverifiedIntervals()) != 0 {
		t.Error("still unverified after confirming")
	}

	// Editing the line afterwards puts it back to unverified: the figure has
	// changed and nobody has checked the new one.
	done.Months = 72
	again, err := r.PutInterval(done)
	if err != nil {
		t.Fatal(err)
	}
	if again.Confirmed {
		t.Error("an edited figure stayed confirmed")
	}
}

// An interval with no standard, or no edition, is not saved. This tool asserts
// none of its own, so a figure with no source has nowhere to come from.
func TestIntervalMustNameItsStandardAndEdition(t *testing.T) {
	r := New()
	cases := []struct {
		name string
		line Interval
		want string
	}{
		{"no standard", Interval{Regime: India, Type: TypeCO2, Kind: KindHydro, Months: 60, Edition: "2024"}, "name the standard"},
		{"no edition", Interval{Regime: India, Type: TypeCO2, Kind: KindHydro, Months: 60, Standard: "IS 2190"}, "edition"},
		{"nought months", Interval{Regime: India, Type: TypeCO2, Kind: KindHydro, Standard: "IS 2190", Edition: "2024"}, "not an interval"},
		{"years in a months box", Interval{Regime: India, Type: TypeCO2, Kind: KindHydro, Months: 600, Standard: "IS 2190", Edition: "2024"}, "months, not years"},
		{"an inspection has no interval", Interval{Regime: India, Type: TypeCO2, Kind: KindInspect, Months: 12, Standard: "IS 2190", Edition: "2024"}, "no interval of its own"},
	}
	for _, tc := range cases {
		if _, err := r.PutInterval(tc.line); err == nil {
			t.Errorf("%s: accepted", tc.name)
		} else if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to mention %q", tc.name, err, tc.want)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// The site roll-up.
// ─────────────────────────────────────────────────────────────────────────────

// A site with one unconfigured unit counts it in its own category and never adds
// it to the number in order. The headline says the unanswerable units before the
// clean ones, and the roll-up is a draft because of them.
func TestSiteRollupCountsUnconfiguredSeparately(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-A", "S1", TypeDryPowder, "6", "kg")
	addUnit(t, r, "EXT-B", "S1", TypeDryPowder, "6", "kg")
	addUnit(t, r, "EXT-C", "S1", TypeCO2, "4.5", "kg") // nothing covers CO2

	powder, err := r.PutInterval(interval(KindRefill, TypeDryPowder, India, 12))
	if err != nil {
		t.Fatal(err)
	}
	powderHydro, err := r.PutInterval(interval(KindHydro, TypeDryPowder, India, 60))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmInterval(powder.ID, "R. Kumar"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmInterval(powderHydro.ID, "R. Kumar"); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"EXT-A", "EXT-B"} {
		if _, err := r.Append(ServiceEntry{Tag: tag, Kind: KindRefill, ServicedOn: MustParseDate("2026-06-01")}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Append(ServiceEntry{Tag: tag, Kind: KindHydro, ServicedOn: MustParseDate("2024-06-01")}); err != nil {
			t.Fatal(err)
		}
	}

	rollup, err := r.Rollup("S1", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	c := rollup.Counts
	if c.Units != 3 {
		t.Fatalf("units = %d", c.Units)
	}
	if c.InOrder != 2 {
		t.Errorf("inOrder = %d, want the two powder units", c.InOrder)
	}
	if c.NoIntervalSet != 1 || c.Unconfigured != 1 {
		t.Errorf("noIntervalSet = %d, unconfigured = %d, want 1 and 1", c.NoIntervalSet, c.Unconfigured)
	}
	if c.InOrder+c.NoIntervalSet != c.Units {
		t.Errorf("the unconfigured unit has been folded somewhere: %+v", c)
	}
	// Broken down by track: the CO2 unit has neither interval.
	if c.RefillUnset != 1 || c.HydroUnset != 1 {
		t.Errorf("refillUnset = %d, hydroUnset = %d", c.RefillUnset, c.HydroUnset)
	}
	// The unanswerable unit is named in the headline before the clean ones, and
	// is sorted to the top of the board.
	if !strings.Contains(rollup.Headline, "1 unit has no due date this tool can work out") {
		t.Errorf("headline = %q", rollup.Headline)
	}
	if at := strings.Index(rollup.Headline, "no due date"); at > strings.Index(rollup.Headline, "in order") {
		t.Errorf("the headline leads with the clean units: %q", rollup.Headline)
	}
	if rollup.Rows[0].Unit.Tag != "EXT-C" {
		t.Errorf("the board leads with %s, not the unanswerable unit", rollup.Rows[0].Unit.Tag)
	}
	if !rollup.Draft || len(rollup.DraftReasons) == 0 {
		t.Fatalf("the roll-up is not a draft: %+v", rollup.DraftReasons)
	}
	if !strings.Contains(strings.Join(rollup.DraftReasons, " | "), "cannot say whether they are due") {
		t.Errorf("draft reasons = %v", rollup.DraftReasons)
	}
}

// An empty site says so plainly rather than reading as a site with nothing wrong
// with it.
func TestEmptySiteDoesNotReadAsClean(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	rollup, err := r.Rollup("S1", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	if rollup.Headline != "No extinguishers on the register for this site." {
		t.Fatalf("headline = %q", rollup.Headline)
	}
	if rollup.Counts.InOrder != 0 {
		t.Error("an empty site has units in order")
	}
}

// Every unit confirmed, serviced and current: only then is the roll-up not a
// draft.
func TestAFullyConfiguredSiteIsNotADraft(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", Philippines)
	addUnit(t, r, "EXT-A", "S1", TypeWater, "9", "L")
	for _, kind := range IntervalKinds() {
		line, err := r.PutInterval(interval(kind, TypeWater, Philippines, 12))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.ConfirmInterval(line.ID, "M. Santos"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Append(ServiceEntry{Tag: "EXT-A", Kind: kind, ServicedOn: MustParseDate("2026-10-01")}); err != nil {
			t.Fatal(err)
		}
	}
	rollup, err := r.Rollup("S1", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	if rollup.Draft {
		t.Fatalf("still a draft: %v", rollup.DraftReasons)
	}
	if rollup.Counts.InOrder != 1 {
		t.Errorf("inOrder = %d", rollup.Counts.InOrder)
	}
}

// A site that cannot be found is an error, not an empty board that reads clean.
func TestUnknownSiteIsAnError(t *testing.T) {
	r := New()
	if _, err := r.Rollup("nope", Today()); err == nil {
		t.Fatal("an unknown site returned a board")
	}
}

// A unit cannot be put on a site that is not on the register.
func TestUnitNeedsItsSite(t *testing.T) {
	r := New()
	if _, err := r.PutUnit(Unit{Tag: "EXT-1", SiteCode: "nowhere", Type: TypeCO2}); err == nil {
		t.Fatal("a unit was filed against a site that does not exist")
	}
}

// Sites with units on them cannot be deleted either.
func TestSiteWithUnitsCannotBeDeleted(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeCO2, "4.5", "kg")
	if err := r.RemoveSite("S1"); err == nil {
		t.Fatal("a site with extinguishers on it was deleted")
	}
	if err := r.RemoveUnit("EXT-1"); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveSite("S1"); err != nil {
		t.Fatalf("an empty site could not be deleted: %v", err)
	}
}

// Rollups orders the worst site first, so the contractor opens on the building
// that needs a van sent to it.
func TestRollupsPutTheWorstSiteFirst(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "AAA-quiet", India)
	addSite(t, r, "ZZZ-bad", India)
	addUnit(t, r, "EXT-1", "AAA-quiet", TypeDryPowder, "6", "kg")
	addUnit(t, r, "EXT-2", "ZZZ-bad", TypeDryPowder, "6", "kg")

	line, _ := r.PutInterval(interval(KindRefill, TypeDryPowder, India, 12))
	hydro, _ := r.PutInterval(interval(KindHydro, TypeDryPowder, India, 60))
	_, _ = r.ConfirmInterval(line.ID, "R. Kumar")
	_, _ = r.ConfirmInterval(hydro.ID, "R. Kumar")
	for _, e := range []ServiceEntry{
		{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-11-01")},
		{Tag: "EXT-1", Kind: KindHydro, ServicedOn: MustParseDate("2026-11-01")},
		{Tag: "EXT-2", Kind: KindRefill, ServicedOn: MustParseDate("2020-01-01")},
		{Tag: "EXT-2", Kind: KindHydro, ServicedOn: MustParseDate("2020-01-01")},
	} {
		if _, err := r.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	rollups := r.Rollups(MustParseDate("2026-12-15"))
	if len(rollups) != 2 {
		t.Fatalf("rollups = %d", len(rollups))
	}
	if rollups[0].Site.Code != "ZZZ-bad" {
		t.Fatalf("the quiet site sorted first: %s", rollups[0].Site.Code)
	}
}
