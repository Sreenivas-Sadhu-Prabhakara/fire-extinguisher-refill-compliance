package fireext

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Settings is the handful of things the contractor sets once.
type Settings struct {
	// Company is the contractor's own name, printed on prepared reminders.
	Company string `json:"company"`
	// LeadDays is how far ahead a due date turns amber. This tool's own
	// convention, not a rule from anywhere.
	LeadDays int    `json:"leadDays"`
	Notes    string `json:"notes"`
}

// DefaultSettings is an empty company name and the thirty-day lead.
func DefaultSettings() Settings { return Settings{LeadDays: DefaultLeadDays} }

// Register is everything the tool holds, and the aggregate every rule runs
// against.
//
// Three of the five collections behave differently and the difference is the
// design:
//
//   - Sites and Units are asset master data. They are edited, because a
//     mis-typed stairwell is a mis-typed stairwell. A unit that has any service
//     history cannot be deleted at all.
//   - Intervals are the operator's own reference data, read out of standards.
//     They are edited and deleted, and each one is unverified until confirmed.
//   - Services is evidence. It is append-only. There is no method on this type
//     that changes or removes an entry, and there is no API route that does
//     either. A correction is an appended entry naming the one it supersedes.
//   - Reminders are append-only too, and confirming one as sent is one-way.
type Register struct {
	Settings  Settings       `json:"settings"`
	Sites     []Site         `json:"sites"`
	Units     []Unit         `json:"units"`
	Intervals []Interval     `json:"intervals"`
	Services  []ServiceEntry `json:"services"`
	Reminders []Reminder     `json:"reminders"`
	// NextSeq is the counter behind every appended entry's id. It only ever goes
	// up, so an id is never reused even after the file has been hand-edited.
	NextSeq int `json:"nextSeq"`
	// Clock is swapped in tests. Nil means the real clock.
	Clock func() time.Time `json:"-"`
}

// New is an empty register with nothing seeded in it — no sites, no units, and
// above all no intervals.
func New() *Register {
	return &Register{
		Settings:  DefaultSettings(),
		Sites:     []Site{},
		Units:     []Unit{},
		Intervals: []Interval{},
		Services:  []ServiceEntry{},
		Reminders: []Reminder{},
		NextSeq:   1,
	}
}

func (r *Register) now() time.Time {
	if r.Clock != nil {
		return r.Clock()
	}
	return time.Now()
}

func (r *Register) today() Date {
	now := r.now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// Normalise repairs a register loaded from a file written by an older build or
// edited by hand: it fills in nil slices, clamps the lead, re-derives the
// superseded links from the corrections themselves, and pushes the sequence
// counter past the highest id in use.
func (r *Register) Normalise() {
	if r.Sites == nil {
		r.Sites = []Site{}
	}
	if r.Units == nil {
		r.Units = []Unit{}
	}
	if r.Intervals == nil {
		r.Intervals = []Interval{}
	}
	if r.Services == nil {
		r.Services = []ServiceEntry{}
	}
	if r.Reminders == nil {
		r.Reminders = []Reminder{}
	}
	if r.Settings.LeadDays <= 0 {
		r.Settings.LeadDays = DefaultLeadDays
	}
	if r.Settings.LeadDays > MaxLeadDays {
		r.Settings.LeadDays = MaxLeadDays
	}
	for i := range r.Intervals {
		if strings.TrimSpace(r.Intervals[i].ID) == "" {
			r.Intervals[i].ID = r.Intervals[i].Key()
		}
	}
	// The superseded link is derived from the corrections, never trusted from
	// the file: a hand-edited SupersededBy that points nowhere would hide a
	// standing entry from every due date in the tool.
	byID := map[string]int{}
	for i := range r.Services {
		r.Services[i].SupersededBy = ""
		if id := strings.TrimSpace(r.Services[i].ID); id != "" {
			byID[id] = i
		}
		if r.Services[i].Seq >= r.NextSeq {
			r.NextSeq = r.Services[i].Seq + 1
		}
	}
	for _, entry := range r.Services {
		target := strings.TrimSpace(entry.Supersedes)
		if target == "" {
			continue
		}
		if at, ok := byID[target]; ok {
			r.Services[at].SupersededBy = entry.ID
		}
	}
	for i := range r.Reminders {
		if r.Reminders[i].Seq >= r.NextSeq {
			r.NextSeq = r.Reminders[i].Seq + 1
		}
	}
	if r.NextSeq < 1 {
		r.NextSeq = 1
	}
}

func (r *Register) takeSeq() int {
	if r.NextSeq < 1 {
		r.NextSeq = 1
	}
	seq := r.NextSeq
	r.NextSeq++
	return seq
}

// ---------- sites ----------

// FindSite returns a site by code.
func (r *Register) FindSite(code string) (Site, bool) {
	for _, site := range r.Sites {
		if strings.EqualFold(site.Code, code) {
			return site, true
		}
	}
	return Site{}, false
}

// PutSite adds or updates a site.
func (r *Register) PutSite(site Site) (Site, error) {
	site.Code = strings.TrimSpace(site.Code)
	site.Name = strings.TrimSpace(site.Name)
	if err := site.Validate(); err != nil {
		return Site{}, err
	}
	for i, existing := range r.Sites {
		if strings.EqualFold(existing.Code, site.Code) {
			// A site's regime decides which half of the interval table its units
			// are measured against, so changing it re-measures every cylinder in
			// the building. That is the operator's call to make, and the board
			// shows the consequence the moment it is saved.
			r.Sites[i] = site
			r.sortSites()
			return site, nil
		}
	}
	r.Sites = append(r.Sites, site)
	r.sortSites()
	return site, nil
}

// RemoveSite deletes a site that has no units on it.
func (r *Register) RemoveSite(code string) error {
	for _, unit := range r.Units {
		if strings.EqualFold(unit.SiteCode, code) {
			return fmt.Errorf("site %s still has extinguishers on it; move or withdraw them first", code)
		}
	}
	for i, site := range r.Sites {
		if strings.EqualFold(site.Code, code) {
			r.Sites = append(r.Sites[:i], r.Sites[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no site %q is on the register", code)
}

func (r *Register) sortSites() {
	sort.SliceStable(r.Sites, func(a, b int) bool { return r.Sites[a].Code < r.Sites[b].Code })
}

// ---------- units ----------

// FindUnit returns a unit by asset tag.
func (r *Register) FindUnit(tag string) (Unit, bool) {
	for _, unit := range r.Units {
		if strings.EqualFold(unit.Tag, tag) {
			return unit, true
		}
	}
	return Unit{}, false
}

// PutUnit adds or updates an extinguisher on the asset register.
func (r *Register) PutUnit(unit Unit) (Unit, error) {
	unit.Tag = strings.TrimSpace(unit.Tag)
	unit.SiteCode = strings.TrimSpace(unit.SiteCode)
	if err := unit.Validate(); err != nil {
		return Unit{}, err
	}
	if _, ok := r.FindSite(unit.SiteCode); !ok {
		return Unit{}, fmt.Errorf("there is no site %q on the register; add the client site first", unit.SiteCode)
	}
	for i, existing := range r.Units {
		if strings.EqualFold(existing.Tag, unit.Tag) {
			r.Units[i] = unit
			r.sortUnits()
			return unit, nil
		}
	}
	r.Units = append(r.Units, unit)
	r.sortUnits()
	return unit, nil
}

// RemoveUnit deletes an extinguisher that has no service history.
//
// Once a unit has even one service entry it can never be deleted, because
// deleting it would delete the evidence with it. A unit that has gone is
// withdrawn by appending a withdrawal entry, which keeps the whole history and
// stops it being counted.
func (r *Register) RemoveUnit(tag string) error {
	if len(r.EntriesFor(tag)) > 0 {
		return fmt.Errorf("unit %s has service history and cannot be deleted — append a 'withdrawn from service' entry instead, which keeps the record", tag)
	}
	for i, unit := range r.Units {
		if strings.EqualFold(unit.Tag, tag) {
			r.Units = append(r.Units[:i], r.Units[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no extinguisher with tag %q is on the register", tag)
}

func (r *Register) sortUnits() {
	sort.SliceStable(r.Units, func(a, b int) bool {
		if r.Units[a].SiteCode != r.Units[b].SiteCode {
			return r.Units[a].SiteCode < r.Units[b].SiteCode
		}
		return r.Units[a].Tag < r.Units[b].Tag
	})
}

// UnitsAt lists the extinguishers at one site.
func (r *Register) UnitsAt(code string) []Unit {
	out := []Unit{}
	for _, unit := range r.Units {
		if strings.EqualFold(unit.SiteCode, code) {
			out = append(out, unit)
		}
	}
	return out
}

// ---------- intervals ----------

// PutInterval adds or replaces one line of the interval table.
//
// Confirmed is forced to false on every save, whatever the caller sent. The only
// way a figure becomes confirmed is the explicit confirm step, with a name
// against it — which is the point: somebody has to say they read it.
func (r *Register) PutInterval(line Interval) (Interval, error) {
	line.Standard = strings.TrimSpace(line.Standard)
	line.Edition = strings.TrimSpace(line.Edition)
	line.Clause = strings.TrimSpace(line.Clause)
	if err := line.Validate(); err != nil {
		return Interval{}, err
	}
	line.ID = line.Key()
	line.Confirmed = false
	line.ConfirmedBy = ""
	line.ConfirmedOn = Date{}
	if line.NotedOn.Zero() {
		line.NotedOn = r.today()
	}
	for i, existing := range r.Intervals {
		if existing.ID == line.ID {
			r.Intervals[i] = line
			r.sortIntervals()
			return line, nil
		}
	}
	r.Intervals = append(r.Intervals, line)
	r.sortIntervals()
	return line, nil
}

// ConfirmInterval records that a named person has checked one figure against the
// standard it cites. Until then every verdict resting on it is marked unverified
// and every report it touches is stamped DRAFT.
func (r *Register) ConfirmInterval(id, by string) (Interval, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return Interval{}, fmt.Errorf("confirming an interval means putting a name to it: who checked this figure against the standard?")
	}
	for i, line := range r.Intervals {
		if line.ID == id {
			r.Intervals[i].Confirmed = true
			r.Intervals[i].ConfirmedBy = by
			r.Intervals[i].ConfirmedOn = r.today()
			return r.Intervals[i], nil
		}
	}
	return Interval{}, fmt.Errorf("no interval line %q is in the table", id)
}

// RemoveInterval deletes a line. The interval table is the operator's own
// reference data rather than evidence, so it can be corrected by deletion — but
// every unit that relied on the line goes straight back to reading "no interval
// set", which is the honest consequence.
func (r *Register) RemoveInterval(id string) error {
	for i, line := range r.Intervals {
		if line.ID == id {
			r.Intervals = append(r.Intervals[:i], r.Intervals[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no interval line %q is in the table", id)
}

func (r *Register) sortIntervals() {
	sort.SliceStable(r.Intervals, func(a, b int) bool { return r.Intervals[a].ID < r.Intervals[b].ID })
}

// UnverifiedIntervals lists the lines nobody has confirmed yet.
func (r *Register) UnverifiedIntervals() []Interval {
	out := []Interval{}
	for _, line := range r.Intervals {
		if !line.Confirmed {
			out = append(out, line)
		}
	}
	return out
}

// ---------- service history: append only ----------

// EntriesFor is one unit's whole log, newest first, corrections and superseded
// entries included.
func (r *Register) EntriesFor(tag string) []ServiceEntry {
	out := []ServiceEntry{}
	for _, entry := range r.Services {
		if strings.EqualFold(entry.Tag, tag) {
			out = append(out, entry)
		}
	}
	sortEntries(out)
	return out
}

// FindEntry returns one entry by id.
func (r *Register) FindEntry(id string) (ServiceEntry, bool) {
	for _, entry := range r.Services {
		if entry.ID == id {
			return entry, true
		}
	}
	return ServiceEntry{}, false
}

// Append adds one entry to the service history. It is the only way the history
// ever changes.
//
// What the caller supplies: the tag, the kind, the asserted service date, the
// technician, the reference, the notes, and — for a correction — the id of the
// entry being superseded. What the caller cannot supply, at all: the id, the
// sequence number, the recording timestamp, and the superseded link on the older
// entry. Those are set here from this machine's clock and counter, which is what
// makes a back-dated assertion visible as one instead of indistinguishable from a
// contemporaneous record.
func (r *Register) Append(in ServiceEntry) (ServiceEntry, error) {
	in.Tag = strings.TrimSpace(in.Tag)
	unit, ok := r.FindUnit(in.Tag)
	if !ok {
		return ServiceEntry{}, fmt.Errorf("no extinguisher with tag %q is on the register; add the unit before recording work on it", in.Tag)
	}
	if err := in.validateAgainst(r.today()); err != nil {
		return ServiceEntry{}, err
	}
	if !in.ServicedOn.Zero() && !unit.Manufactured.Zero() && in.ServicedOn.Before(unit.Manufactured) {
		return ServiceEntry{}, fmt.Errorf("%s is before unit %s was made on %s", in.ServicedOn, unit.Tag, unit.Manufactured)
	}

	supersedes := strings.TrimSpace(in.Supersedes)
	var target ServiceEntry
	if supersedes != "" {
		target, ok = r.FindEntry(supersedes)
		if !ok {
			return ServiceEntry{}, fmt.Errorf("there is no entry %q to correct", supersedes)
		}
		if !strings.EqualFold(target.Tag, in.Tag) {
			return ServiceEntry{}, fmt.Errorf("entry %s is against unit %s, not %s", supersedes, target.Tag, in.Tag)
		}
		if target.Superseded() {
			return ServiceEntry{}, fmt.Errorf("entry %s has already been corrected by %s; correct that one instead, so the chain of corrections stays readable", supersedes, target.SupersededBy)
		}
	}

	now := r.now()
	entry := ServiceEntry{
		Seq:        r.takeSeq(),
		Tag:        unit.Tag,
		Kind:       in.Kind,
		ServicedOn: in.ServicedOn,
		RecordedAt: now,
		Technician: strings.TrimSpace(in.Technician),
		Reference:  strings.TrimSpace(in.Reference),
		Notes:      strings.TrimSpace(in.Notes),
		Supersedes: supersedes,
	}
	entry.ID = fmt.Sprintf("e-%06d", entry.Seq)

	r.Services = append(r.Services, entry)
	if supersedes != "" {
		for i := range r.Services {
			if r.Services[i].ID == supersedes {
				r.Services[i].SupersededBy = entry.ID
			}
		}
	}
	return entry, nil
}

// AllEntries is the whole history across every unit, newest first.
func (r *Register) AllEntries() []ServiceEntry {
	out := append([]ServiceEntry{}, r.Services...)
	sortEntries(out)
	return out
}

// ---------- boards and roll-ups ----------

// LeadDays is the amber window in use.
func (r *Register) LeadDays() int {
	if r.Settings.LeadDays <= 0 {
		return DefaultLeadDays
	}
	if r.Settings.LeadDays > MaxLeadDays {
		return MaxLeadDays
	}
	return r.Settings.LeadDays
}

// Row builds the board row for one unit.
func (r *Register) Row(unit Unit, asOf Date) UnitRow {
	site, _ := r.FindSite(unit.SiteCode)
	return RowFor(unit, site, r.Intervals, r.EntriesFor(unit.Tag), asOf, r.LeadDays())
}

// Board is every unit on every site, worst first.
func (r *Register) Board(asOf Date) []UnitRow {
	rows := make([]UnitRow, 0, len(r.Units))
	for _, unit := range r.Units {
		rows = append(rows, r.Row(unit, asOf))
	}
	SortRows(rows)
	return rows
}

// Rollup is one client site's board with its counts, its headline and its draft
// flags.
func (r *Register) Rollup(code string, asOf Date) (SiteRollup, error) {
	site, ok := r.FindSite(code)
	if !ok {
		return SiteRollup{}, fmt.Errorf("no site %q is on the register", code)
	}
	out := SiteRollup{Site: site, AsOf: asOf, Rows: []UnitRow{}}
	for _, unit := range r.UnitsAt(site.Code) {
		out.Rows = append(out.Rows, r.Row(unit, asOf))
	}
	SortRows(out.Rows)
	out.Counts = Summarise(out.Rows)
	out.finish()
	return out, nil
}

// Rollups is every site's roll-up, worst site first.
func (r *Register) Rollups(asOf Date) []SiteRollup {
	out := make([]SiteRollup, 0, len(r.Sites))
	for _, site := range r.Sites {
		rollup, err := r.Rollup(site.Code, asOf)
		if err != nil {
			continue
		}
		out = append(out, rollup)
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a].Counts, out[b].Counts
		if x.Discharged+x.Overdue != y.Discharged+y.Overdue {
			return x.Discharged+x.Overdue > y.Discharged+y.Overdue
		}
		if x.Unconfigured != y.Unconfigured {
			return x.Unconfigured > y.Unconfigured
		}
		if x.DueSoon != y.DueSoon {
			return x.DueSoon > y.DueSoon
		}
		return out[a].Site.Code < out[b].Site.Code
	})
	return out
}

// Totals is the whole book in one strip of figures.
func (r *Register) Totals(asOf Date) Counts { return Summarise(r.Board(asOf)) }

// ---------- reminders ----------

// PrepareReminder writes the message for a site and files it as prepared. It
// sends nothing: the operator taps one of the two links from their own phone.
func (r *Register) PrepareReminder(code string, asOf Date, preparedBy string) (Reminder, error) {
	rollup, err := r.Rollup(code, asOf)
	if err != nil {
		return Reminder{}, err
	}
	digits, err := NormaliseNumber(rollup.Site.Contact)
	if err != nil {
		return Reminder{}, err
	}
	text := ComposeReminder(rollup, r.Settings.Company)
	reminder := Reminder{
		Seq:          r.takeSeq(),
		SiteCode:     rollup.Site.Code,
		To:           rollup.Site.Contact,
		Digits:       digits,
		ToName:       rollup.Site.ContactName,
		Text:         text,
		WhatsAppLink: WhatsAppLink(digits, text),
		SMSLink:      SMSLink(digits, text),
		AsOf:         asOf,
		PreparedAt:   r.now(),
		PreparedBy:   strings.TrimSpace(preparedBy),
	}
	reminder.ID = fmt.Sprintf("r-%06d", reminder.Seq)
	r.Reminders = append(r.Reminders, reminder)
	return reminder, nil
}

// ConfirmSent records the operator's own statement that they sent one. It can be
// done once: there is no un-send, because the thing being recorded happened
// outside this tool and this tool cannot unhappen it.
func (r *Register) ConfirmSent(id, by, via, note string) (Reminder, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return Reminder{}, fmt.Errorf("marking a reminder sent means putting a name to it")
	}
	for i, reminder := range r.Reminders {
		if reminder.ID != id {
			continue
		}
		if reminder.Sent() {
			return Reminder{}, fmt.Errorf("reminder %s was already marked sent by %s", id, orSomebody(reminder.SentBy))
		}
		when := r.now()
		r.Reminders[i].SentConfirmedAt = &when
		r.Reminders[i].SentBy = by
		r.Reminders[i].SentVia = strings.TrimSpace(via)
		r.Reminders[i].Note = strings.TrimSpace(note)
		return r.Reminders[i], nil
	}
	return Reminder{}, fmt.Errorf("no reminder %q has been prepared", id)
}

// RemindersFor lists a site's prepared reminders, newest first.
func (r *Register) RemindersFor(code string) []Reminder {
	out := []Reminder{}
	for _, reminder := range r.Reminders {
		if code == "" || strings.EqualFold(reminder.SiteCode, code) {
			out = append(out, reminder)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Seq > out[b].Seq })
	return out
}
