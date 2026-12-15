package effluent

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SchemaVersion is the shape of the data file, separate from the canonical form
// the entries are hashed under.
const SchemaVersion = 1

// Point is a monitoring point: a place a reading is taken, named by the
// operator. The tool ships none, because which points a unit logs — the ETP
// final outlet, the CETP inlet chamber, the RO permeate, the reject line, the
// evaporator feed — depends on the plant and on the conditions in its own
// consent.
type Point struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// LoggingFrom is the first day a reading is required here. Days before it
	// are reported as not required rather than as gaps, so adding a point today
	// does not invent two years of violations.
	LoggingFrom Date `json:"loggingFrom"`
	// LoggingTo is the last day a reading is required, for a point taken out of
	// service. Zero means it is still in service.
	LoggingTo Date       `json:"loggingTo"`
	Note      string     `json:"note"`
	Required  []Quantity `json:"required"`
}

// Validate checks a monitoring point before it is stored.
func (p *Point) Validate() error {
	p.ID = strings.TrimSpace(p.ID)
	p.Label = strings.TrimSpace(p.Label)
	p.Note = strings.TrimSpace(p.Note)
	if p.ID == "" {
		return fmt.Errorf("a monitoring point needs a short identifier")
	}
	if strings.ContainsAny(p.ID, "\n\r\t|") {
		return fmt.Errorf("a monitoring point identifier cannot contain a tab, a newline or a vertical bar")
	}
	if p.Label == "" {
		return fmt.Errorf("a monitoring point needs a name — what an inspector would call it")
	}
	if !p.LoggingFrom.Zero() && !p.LoggingTo.Zero() && p.LoggingTo.Before(p.LoggingFrom) {
		return fmt.Errorf("this point cannot stop being logged (%s) before it starts (%s)", p.LoggingTo, p.LoggingFrom)
	}
	seen := map[Quantity]bool{}
	cleaned := []Quantity{}
	for _, q := range p.Required {
		if _, ok := q.Describe(); !ok {
			return fmt.Errorf("%q is not a parameter this tool records", string(q))
		}
		if !seen[q] {
			seen[q] = true
			cleaned = append(cleaned, q)
		}
	}
	p.Required = cleaned
	return nil
}

// RequiredOn reports whether a reading is required at this point on a day.
func (p Point) RequiredOn(on Date) (bool, string) {
	if !p.LoggingFrom.Zero() && on.Before(p.LoggingFrom) {
		return false, "before this point started being logged on " + p.LoggingFrom.String()
	}
	if !p.LoggingTo.Zero() && on.After(p.LoggingTo) {
		return false, "after this point stopped being logged on " + p.LoggingTo.String()
	}
	return true, ""
}

// UnitDetails is who the register belongs to, in the operator's own words. It
// is printed on exports so a sheet handed over is identifiable.
type UnitDetails struct {
	Name    string `json:"name"`
	Cluster string `json:"cluster"`
	CETP    string `json:"cetp"`
	Board   string `json:"board"`
	Address string `json:"address"`
	Note    string `json:"note"`
}

// Register is the whole data file: who the unit is, what it monitors, what its
// consent says, and the append-only chain of daily readings.
type Register struct {
	SchemaVersion int         `json:"schemaVersion"`
	Unit          UnitDetails `json:"unit"`
	Points        []Point     `json:"points"`
	Limits        []Limit     `json:"limits"`
	Consents      []Consent   `json:"consents"`
	Entries       []Entry     `json:"entries"`
}

// New is an empty register. It ships with no points, no limits and no consent
// records: every one of those is specific to the unit.
func New() *Register {
	return &Register{
		SchemaVersion: SchemaVersion,
		Points:        []Point{},
		Limits:        []Limit{},
		Consents:      []Consent{},
		Entries:       []Entry{},
	}
}

// Normalise fixes up a loaded file: nil slices become empty ones, entries are
// put back in sequence order, and each entry's readings go into the fixed
// parameter order the canonical form uses.
func (r *Register) Normalise() {
	if r.SchemaVersion == 0 {
		r.SchemaVersion = SchemaVersion
	}
	if r.Points == nil {
		r.Points = []Point{}
	}
	if r.Limits == nil {
		r.Limits = []Limit{}
	}
	if r.Consents == nil {
		r.Consents = []Consent{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	sort.SliceStable(r.Entries, func(i, j int) bool { return r.Entries[i].Seq < r.Entries[j].Seq })
	for i := range r.Entries {
		if r.Entries[i].Readings == nil {
			r.Entries[i].Readings = []Reading{}
		}
		sortReadings(r.Entries[i].Readings)
	}
}

// ---------- monitoring points ----------

// Point looks a monitoring point up by identifier.
func (r *Register) Point(id string) (Point, bool) {
	for _, p := range r.Points {
		if p.ID == id {
			return p, true
		}
	}
	return Point{}, false
}

// PutPoint adds or replaces a monitoring point. Points are configuration, not
// the register: changing one does not change a single recorded reading.
func (r *Register) PutPoint(p Point) error {
	if err := p.Validate(); err != nil {
		return err
	}
	for i := range r.Points {
		if r.Points[i].ID == p.ID {
			r.Points[i] = p
			return nil
		}
	}
	r.Points = append(r.Points, p)
	return nil
}

// RemovePoint deletes a monitoring point that has no readings against it. Once
// a reading exists the point is part of the register's history and stays.
func (r *Register) RemovePoint(id string) error {
	for _, e := range r.Entries {
		if e.Point == id {
			return fmt.Errorf("monitoring point %q has readings recorded against it, so it stays on the register — set its last logged day instead", id)
		}
	}
	for i := range r.Points {
		if r.Points[i].ID == id {
			r.Points = append(r.Points[:i], r.Points[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no monitoring point %q", id)
}

// ---------- limits and consents ----------

// Limit looks a limit up by identifier.
func (r *Register) Limit(id string) (Limit, bool) {
	for _, l := range r.Limits {
		if l.ID == id {
			return l, true
		}
	}
	return Limit{}, false
}

// PutLimit adds or replaces a consented limit.
//
// Replacing one always clears its confirmation. A figure that has been changed
// has not been read back against the consent document in its new form, and the
// tool will not carry somebody else's confirmation over to a number they never
// saw.
func (r *Register) PutLimit(l Limit) (Limit, error) {
	if err := l.Validate(); err != nil {
		return Limit{}, err
	}
	if l.Point != "" {
		if _, ok := r.Point(l.Point); !ok {
			return Limit{}, fmt.Errorf("there is no monitoring point %q to apply this limit at", l.Point)
		}
	}
	l.Confirmed = false
	l.ConfirmedBy = ""
	l.ConfirmedAt = time.Time{}
	if l.ID == "" {
		l.ID = r.nextLimitID(l)
	}
	for i := range r.Limits {
		if r.Limits[i].ID == l.ID {
			r.Limits[i] = l
			return l, nil
		}
	}
	r.Limits = append(r.Limits, l)
	return l, nil
}

func (r *Register) nextLimitID(l Limit) string {
	base := string(l.Quantity) + "-" + string(l.Bound)
	if l.Point != "" {
		base = l.Point + "-" + base
	}
	id := base
	for n := 2; ; n++ {
		if _, taken := r.Limit(id); !taken {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
}

// ConfirmLimit records that a person has read the figure back against the
// consent document. This is the gate: until it is done there is no excursion
// verdict against this limit, in either direction.
func (r *Register) ConfirmLimit(id, by string, now time.Time) (Limit, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		return Limit{}, fmt.Errorf("say who checked the figure against the consent document")
	}
	for i := range r.Limits {
		if r.Limits[i].ID == id {
			r.Limits[i].Confirmed = true
			r.Limits[i].ConfirmedBy = by
			r.Limits[i].ConfirmedAt = now.Round(0)
			return r.Limits[i], nil
		}
	}
	return Limit{}, fmt.Errorf("there is no limit %q", id)
}

// RemoveLimit deletes a limit that has not been confirmed, for a figure typed
// in by mistake. A confirmed limit is not deleted: past verdicts were given
// against it. Supersede it instead, with a new limit dated from the day the
// revised condition applies.
func (r *Register) RemoveLimit(id string) error {
	for i := range r.Limits {
		if r.Limits[i].ID == id {
			if r.Limits[i].Confirmed {
				return fmt.Errorf("limit %q has been confirmed against the consent document and verdicts have been given against it — add the revised condition with its own effective-from date instead of deleting this one", id)
			}
			r.Limits = append(r.Limits[:i], r.Limits[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no limit %q", id)
}

// PutConsent adds or replaces a consent or authorisation record, keyed by the
// reference printed on the document.
func (r *Register) PutConsent(c Consent) error {
	if err := c.Validate(); err != nil {
		return err
	}
	for i := range r.Consents {
		if r.Consents[i].Reference == c.Reference {
			r.Consents[i] = c
			return nil
		}
	}
	r.Consents = append(r.Consents, c)
	return nil
}

// RemoveConsent deletes a consent record. The limits that cite it keep their
// reference — the citation is text read off a document, not a foreign key.
func (r *Register) RemoveConsent(reference string) error {
	for i := range r.Consents {
		if r.Consents[i].Reference == reference {
			r.Consents = append(r.Consents[:i], r.Consents[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no consent record %q", reference)
}

// UnconfirmedLimits lists the limits still waiting to be checked against the
// consent document. Any output that touches one of them is stamped a draft.
func (r *Register) UnconfirmedLimits() []Limit {
	out := []Limit{}
	for _, l := range r.Limits {
		if !l.Confirmed {
			out = append(out, l)
		}
	}
	return out
}

// ---------- the append-only chain ----------

// Append writes one entry to the end of the register.
//
// This is the only way an entry ever enters the register and there is no way
// one ever leaves it. The recording time is taken from now, here, inside this
// method: a RecordedAt sent by a caller is discarded, because the whole value
// of the field is that the person writing the entry did not choose it.
func (r *Register) Append(draft Entry, now time.Time) (Entry, error) {
	now = now.Round(0) // drop the monotonic reading so it round-trips through JSON
	e := Entry{
		Version:     CanonicalV1,
		Point:       strings.TrimSpace(draft.Point),
		ReadingDate: draft.ReadingDate,
		SampleTime:  strings.TrimSpace(draft.SampleTime),
		MeterNote:   strings.TrimSpace(draft.MeterNote),
		Operator:    strings.TrimSpace(draft.Operator),
		Remark:      strings.TrimSpace(draft.Remark),
		Supersedes:  draft.Supersedes,
		Reason:      strings.TrimSpace(draft.Reason),
		RecordedAt:  now,
	}

	if _, ok := r.Point(e.Point); !ok {
		return Entry{}, fmt.Errorf("there is no monitoring point %q — add the point first", e.Point)
	}
	if e.ReadingDate.Zero() {
		return Entry{}, fmt.Errorf("say which day this reading was taken on")
	}
	today := DateOf(now)
	if e.ReadingDate.After(today) {
		return Entry{}, fmt.Errorf("the reading date %s is in the future — a reading cannot be logged before it is taken", e.ReadingDate)
	}
	if e.Operator == "" {
		return Entry{}, fmt.Errorf("say who recorded this reading")
	}
	if len(draft.Readings) == 0 {
		return Entry{}, fmt.Errorf("an entry needs at least one reading — an entry with no values would read as a logged day with nothing in it")
	}

	seen := map[Quantity]bool{}
	for _, in := range draft.Readings {
		q, err := ParseQuantity(string(in.Quantity))
		if err != nil {
			return Entry{}, err
		}
		if seen[q] {
			return Entry{}, fmt.Errorf("%s is given twice in this entry", q.Label())
		}
		seen[q] = true
		if err := ValidateValue(q, in.Value); err != nil {
			return Entry{}, err
		}
		e.Readings = append(e.Readings, Reading{Quantity: q, Value: in.Value, Unit: q.Unit()})
	}
	sortReadings(e.Readings)

	if e.Supersedes != 0 {
		original, found := r.entry(e.Supersedes)
		if !found {
			return Entry{}, fmt.Errorf("there is no entry %d to correct", e.Supersedes)
		}
		if original.Point != e.Point {
			return Entry{}, fmt.Errorf("entry %d is a reading at %q, not at %q", e.Supersedes, original.Point, e.Point)
		}
		if !original.ReadingDate.Equal(e.ReadingDate) {
			return Entry{}, fmt.Errorf("entry %d is the reading for %s — a correction keeps the same reading date", e.Supersedes, original.ReadingDate)
		}
		if r.supersededBy(e.Supersedes) != 0 {
			return Entry{}, fmt.Errorf("entry %d has already been corrected by entry %d — correct that one instead", e.Supersedes, r.supersededBy(e.Supersedes))
		}
		if e.Reason == "" {
			return Entry{}, fmt.Errorf("a correction has to say why the earlier reading was wrong")
		}
	} else if e.Reason != "" {
		return Entry{}, fmt.Errorf("a reason belongs to a correction — say which entry it corrects")
	}

	// A reading outside the point's logged span is accepted as recorded: it is
	// still a reading, and refusing it would push the operator to widen the
	// span instead. It is simply not a day the register will call missing.

	e.Seq = len(r.Entries) + 1
	e.PrevHash = genesisHash
	if len(r.Entries) > 0 {
		e.PrevHash = r.Entries[len(r.Entries)-1].Hash
	}
	hash, err := hashEntry(e)
	if err != nil {
		return Entry{}, err
	}
	e.Hash = hash
	r.Entries = append(r.Entries, e)
	return e, nil
}

func (r *Register) entry(seq int) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Seq == seq {
			return e, true
		}
	}
	return Entry{}, false
}

// supersededBy returns the sequence number of the entry that corrects seq, or 0.
func (r *Register) supersededBy(seq int) int {
	for _, e := range r.Entries {
		if e.Supersedes == seq {
			return e.Seq
		}
	}
	return 0
}

// Verify re-walks the hash chain.
func (r *Register) Verify() VerifyResult { return Verify(r.Entries) }

// ---------- the register view ----------

// DayStatus is what the register says about one day at one point.
type DayStatus string

const (
	// StatusLogged: a reading was recorded.
	StatusLogged DayStatus = "logged"
	// StatusMissing: no reading was recorded, on a day one was required. In
	// this register that is the violation, not an absence of data.
	StatusMissing DayStatus = "missing"
	// StatusNotRequired: the day is in the future, or outside the span this
	// point is logged for.
	StatusNotRequired DayStatus = "not-required"
)

// DayRow is one day at one monitoring point.
type DayRow struct {
	Date   Date      `json:"date"`
	Point  string    `json:"point"`
	Status DayStatus `json:"status"`
	// Why explains a not-required day.
	Why     string  `json:"why"`
	Verdict Verdict `json:"verdict"`
	// Entry is the reading in force for the day: the latest one that has not
	// been corrected by a later entry. Nil on a missing day.
	Entry *Entry `json:"entry"`
	// Superseded holds the earlier readings for this day that have been
	// corrected. They stay in the register and in every export.
	Superseded []Entry `json:"superseded"`
	Flags      []Flag  `json:"flags"`
	LoggedLate bool    `json:"loggedLate"`
	LateDays   int     `json:"lateDays"`
	// MissingParams names parameters this point is set to record that the
	// day's entry does not carry. A partly filled day is not a complete day.
	MissingParams []Quantity `json:"missingParams"`
}

// Summary counts a span of days at one point. Gaps come first because gaps are
// what this register exists to surface.
type Summary struct {
	Point      string `json:"point"`
	PointLabel string `json:"pointLabel"`
	From       Date   `json:"from"`
	To         Date   `json:"to"`
	Days       int    `json:"days"`
	// Missing is the count that matters: days a reading was required and none
	// was recorded.
	Missing      int `json:"missing"`
	Logged       int `json:"logged"`
	NotRequired  int `json:"notRequired"`
	LoggedLate   int `json:"loggedLate"`
	Corrections  int `json:"corrections"`
	Excursions   int `json:"excursions"`
	Unconfirmed  int `json:"unconfirmed"`
	NoLimit      int `json:"noLimit"`
	PartlyFilled int `json:"partlyFilled"`
	// MissingDates is the gap list itself, so the interface can print the days
	// rather than only a number.
	MissingDates   []Date `json:"missingDates"`
	LateDates      []Date `json:"lateDates"`
	ExcursionDates []Date `json:"excursionDates"`
}

// Days builds the register view for one monitoring point over a span of days.
//
// today is passed in rather than read from the clock so the view is a pure
// function of the register and the day it is asked about.
func (r *Register) Days(pointID string, from, to, today Date) ([]DayRow, Summary, error) {
	point, ok := r.Point(pointID)
	if !ok {
		return nil, Summary{}, fmt.Errorf("there is no monitoring point %q", pointID)
	}
	if from.Zero() || to.Zero() {
		return nil, Summary{}, fmt.Errorf("say which days to show, as a from and a to date")
	}
	if to.Before(from) {
		return nil, Summary{}, fmt.Errorf("the last day (%s) is before the first (%s)", to, from)
	}
	if to.DaysSince(from) > 366 {
		return nil, Summary{}, fmt.Errorf("that span is longer than a year — ask for a month or a quarter at a time")
	}

	byDate := map[string][]Entry{}
	for _, e := range r.Entries {
		if e.Point != pointID {
			continue
		}
		byDate[e.ReadingDate.String()] = append(byDate[e.ReadingDate.String()], e)
	}

	rows := []DayRow{}
	summary := Summary{
		Point: pointID, PointLabel: point.Label, From: from, To: to,
		MissingDates: []Date{}, LateDates: []Date{}, ExcursionDates: []Date{},
	}

	for day := from; !day.After(to); day = day.AddDays(1) {
		row := DayRow{Date: day, Point: pointID, Superseded: []Entry{}, Flags: []Flag{}, MissingParams: []Quantity{}}
		sameDay := byDate[day.String()]
		var effective *Entry
		for i := range sameDay {
			if r.supersededBy(sameDay[i].Seq) == 0 {
				e := sameDay[i]
				effective = &e
			} else {
				row.Superseded = append(row.Superseded, sameDay[i])
			}
		}

		required, why := point.RequiredOn(day)
		future := day.After(today)

		switch {
		case effective != nil:
			row.Status = StatusLogged
			row.Entry = effective
			row.LoggedLate = effective.LoggedLate()
			row.LateDays = effective.LateDays()
			for _, reading := range effective.Readings {
				row.Flags = append(row.Flags, CheckReading(r.Limits, r.Consents, pointID, reading, day)...)
			}
			row.Verdict = WorstVerdict(row.Flags)
			for _, q := range point.Required {
				if _, has := effective.Reading(q); !has {
					row.MissingParams = append(row.MissingParams, q)
				}
			}
		case future:
			row.Status = StatusNotRequired
			row.Verdict = VerdictNotRequired
			row.Why = "still to come"
		case !required:
			row.Status = StatusNotRequired
			row.Verdict = VerdictNotRequired
			row.Why = why
		default:
			row.Status = StatusMissing
			row.Verdict = VerdictMissing
		}

		summary.Days++
		switch row.Status {
		case StatusLogged:
			summary.Logged++
			if row.LoggedLate {
				summary.LoggedLate++
				summary.LateDates = append(summary.LateDates, day)
			}
			summary.Corrections += len(row.Superseded)
			if len(row.MissingParams) > 0 {
				summary.PartlyFilled++
			}
			switch row.Verdict {
			case VerdictExcursion:
				summary.Excursions++
				summary.ExcursionDates = append(summary.ExcursionDates, day)
			case VerdictUnconfirmed:
				summary.Unconfirmed++
			case VerdictNoLimit:
				summary.NoLimit++
			}
		case StatusMissing:
			summary.Missing++
			summary.MissingDates = append(summary.MissingDates, day)
		case StatusNotRequired:
			summary.NotRequired++
		}
		rows = append(rows, row)
	}
	return rows, summary, nil
}

// Overview summarises every monitoring point over the same span, so a point
// nobody has logged all month cannot hide behind one that is up to date.
func (r *Register) Overview(from, to, today Date) ([]Summary, error) {
	out := []Summary{}
	for _, p := range r.Points {
		_, summary, err := r.Days(p.ID, from, to, today)
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, nil
}
