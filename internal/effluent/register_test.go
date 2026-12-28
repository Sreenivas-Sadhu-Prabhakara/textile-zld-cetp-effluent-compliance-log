package effluent

import (
	"strings"
	"testing"
	"time"
)

// ---------- helpers shared by the tests in this package ----------

// at is a recording clock reading: a day and an hour, in UTC.
func at(day string, hour int) time.Time {
	d := MustParseDate(day)
	return time.Date(d.Year, d.Month, d.Day, hour, 0, 0, 0, time.UTC)
}

// testRegister is a unit with one monitoring point logged from 1 November 2026.
func testRegister(t *testing.T) *Register {
	t.Helper()
	r := New()
	err := r.PutPoint(Point{
		ID:          "etp-outlet",
		Label:       "ETP final outlet to CETP",
		LoggingFrom: MustParseDate("2026-11-01"),
		Required:    []Quantity{PH, Flow, TDS},
	})
	if err != nil {
		t.Fatalf("PutPoint: %v", err)
	}
	return r
}

// logDay appends a reading. A blank value means that parameter was not
// measured; it is left out rather than stored as nought.
func logDay(t *testing.T, r *Register, readingDay, recordedDay, ph, flow, tds string) Entry {
	t.Helper()
	draft := Entry{
		Point:       "etp-outlet",
		ReadingDate: MustParseDate(readingDay),
		SampleTime:  "09:30",
		Operator:    "S. Kumar",
	}
	for _, pair := range []struct {
		q     Quantity
		value string
	}{{PH, ph}, {Flow, flow}, {TDS, tds}} {
		if strings.TrimSpace(pair.value) == "" {
			continue
		}
		draft.Readings = append(draft.Readings, Reading{Quantity: pair.q, Value: MustParseDecimal(pair.value)})
	}
	e, err := r.Append(draft, at(recordedDay, 9))
	if err != nil {
		t.Fatalf("Append(reading %s, recorded %s): %v", readingDay, recordedDay, err)
	}
	return e
}

func rowFor(t *testing.T, rows []DayRow, day string) DayRow {
	t.Helper()
	want := MustParseDate(day)
	for _, row := range rows {
		if row.Date.Equal(want) {
			return row
		}
	}
	t.Fatalf("no row for %s", day)
	return DayRow{}
}

// ---------- gaps: the whole point of this register ----------

func TestAGapInTheMiddleOfAMonthReadsAsMissing(t *testing.T) {
	r := testRegister(t)
	for _, day := range []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-06", "2026-12-07"} {
		logDay(t, r, day, day, "7.20", "410.000", "2100")
	}
	today := MustParseDate("2026-12-07")
	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-12-01"), MustParseDate("2026-12-07"), today)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Missing != 2 {
		t.Fatalf("missing = %d, want 2 (the 4th and the 5th)", summary.Missing)
	}
	if got := datesToStrings(summary.MissingDates); strings.Join(got, ",") != "2026-12-04,2026-12-05" {
		t.Fatalf("missing dates = %v", got)
	}
	gap := rowFor(t, rows, "2026-12-04")
	if gap.Status != StatusMissing {
		t.Errorf("status = %q, want %q", gap.Status, StatusMissing)
	}
	if gap.Verdict != VerdictMissing {
		t.Errorf("verdict = %q, want %q", gap.Verdict, VerdictMissing)
	}
	// A gap must never present as a reading, and never as nought discharge.
	if gap.Entry != nil {
		t.Error("a missing day carries an entry")
	}
	if len(gap.Flags) != 0 {
		t.Error("a missing day carries reading flags, which would read as a judged day")
	}
	if summary.Logged != 5 {
		t.Errorf("logged = %d, want 5", summary.Logged)
	}
}

func TestAGapAtTheStartOfAMonthReadsAsMissing(t *testing.T) {
	r := testRegister(t)
	for _, day := range []string{"2026-12-05", "2026-12-06", "2026-12-07"} {
		logDay(t, r, day, day, "7.20", "410.000", "2100")
	}
	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-12-01"), MustParseDate("2026-12-07"), MustParseDate("2026-12-07"))
	if err != nil {
		t.Fatal(err)
	}
	if summary.Missing != 4 {
		t.Fatalf("missing = %d, want 4 (the 1st to the 4th)", summary.Missing)
	}
	if rows[0].Status != StatusMissing {
		t.Fatalf("the first day of the span is %q, want missing", rows[0].Status)
	}
	if got := datesToStrings(summary.MissingDates)[0]; got != "2026-12-01" {
		t.Fatalf("first missing date = %s", got)
	}
}

func TestAMonthWithNoReadingsAtAllIsAllMissingAndNotAllClear(t *testing.T) {
	r := testRegister(t)
	// Nothing logged at all in December.
	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-12-01"), MustParseDate("2026-12-31"), MustParseDate("2027-01-15"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 31 {
		t.Fatalf("rows = %d, want 31", len(rows))
	}
	if summary.Missing != 31 {
		t.Fatalf("missing = %d, want 31 — an empty month is thirty-one violations, not a quiet month", summary.Missing)
	}
	if summary.Logged != 0 || summary.Excursions != 0 {
		t.Fatalf("unexpected %+v", summary)
	}
	if len(summary.MissingDates) != 31 {
		t.Fatalf("missing dates = %d, want 31", len(summary.MissingDates))
	}
	for _, row := range rows {
		if row.Status != StatusMissing || row.Verdict != VerdictMissing {
			t.Fatalf("%s is %q/%q, want missing", row.Date, row.Status, row.Verdict)
		}
	}
}

func TestDaysBeforeThePointStartedAndDaysStillToComeAreNotGaps(t *testing.T) {
	r := testRegister(t) // logged from 2026-11-01
	logDay(t, r, "2026-11-02", "2026-11-02", "7.20", "410.000", "2100")
	today := MustParseDate("2026-11-03")
	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-10-29"), MustParseDate("2026-11-05"), today)
	if err != nil {
		t.Fatal(err)
	}
	before := rowFor(t, rows, "2026-10-30")
	if before.Status != StatusNotRequired || !strings.Contains(before.Why, "2026-11-01") {
		t.Errorf("a day before the point started logging: %q / %q", before.Status, before.Why)
	}
	future := rowFor(t, rows, "2026-11-05")
	if future.Status != StatusNotRequired || future.Why != "still to come" {
		t.Errorf("a day in the future: %q / %q", future.Status, future.Why)
	}
	// 1 November and 3 November are real gaps; nothing else is.
	if summary.Missing != 2 {
		t.Fatalf("missing = %d, want 2 (1 and 3 November)", summary.Missing)
	}
	if summary.NotRequired != 5 {
		t.Fatalf("not required = %d, want 5 (29, 30, 31 October and 4, 5 November)", summary.NotRequired)
	}
}

func TestAPartlyFilledDayIsCountedAsPartlyFilled(t *testing.T) {
	r := testRegister(t) // the point is set to record pH, flow and TDS
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "", "")
	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-12-01"), MustParseDate("2026-12-01"), MustParseDate("2026-12-01"))
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if row.Status != StatusLogged {
		t.Fatalf("status = %q", row.Status)
	}
	if len(row.MissingParams) != 2 {
		t.Fatalf("missing parameters = %v, want flow and TDS", row.MissingParams)
	}
	if summary.PartlyFilled != 1 {
		t.Fatalf("partly filled = %d, want 1", summary.PartlyFilled)
	}
	// Crucially, the flow was left blank, not stored as nought.
	if _, has := row.Entry.Reading(Flow); has {
		t.Fatal("a blank flow was stored as a reading")
	}
}

func TestOverviewShowsAPointNobodyLogged(t *testing.T) {
	r := testRegister(t)
	if err := r.PutPoint(Point{ID: "cetp-inlet", Label: "CETP inlet chamber", LoggingFrom: MustParseDate("2026-11-01")}); err != nil {
		t.Fatal(err)
	}
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")

	summaries, err := r.Overview(MustParseDate("2026-12-01"), MustParseDate("2026-12-03"), MustParseDate("2026-12-03"))
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 2 {
		t.Fatalf("summaries = %d, want 2", len(summaries))
	}
	byPoint := map[string]Summary{}
	for _, s := range summaries {
		byPoint[s.Point] = s
	}
	if byPoint["etp-outlet"].Missing != 2 {
		t.Errorf("etp-outlet missing = %d, want 2", byPoint["etp-outlet"].Missing)
	}
	if byPoint["cetp-inlet"].Missing != 3 {
		t.Errorf("cetp-inlet missing = %d, want 3 — a point nobody logged cannot hide behind one that is up to date", byPoint["cetp-inlet"].Missing)
	}
}

// ---------- back-dating ----------

func TestAReadingWrittenAfterItsReadingDateIsMarkedLate(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-09", "7.30", "405.000", "2120") // back-filled a week later

	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-12-01"), MustParseDate("2026-12-02"), MustParseDate("2026-12-09"))
	if err != nil {
		t.Fatal(err)
	}
	onTime := rowFor(t, rows, "2026-12-01")
	if onTime.LoggedLate {
		t.Error("a reading logged on the day is marked late")
	}
	late := rowFor(t, rows, "2026-12-02")
	if !late.LoggedLate || late.LateDays != 7 {
		t.Fatalf("logged late = %v, days = %d, want true / 7", late.LoggedLate, late.LateDays)
	}
	if summary.LoggedLate != 1 || len(summary.LateDates) != 1 {
		t.Fatalf("summary late = %d / %v", summary.LoggedLate, summary.LateDates)
	}
}

func TestACallerCannotChooseTheRecordingTime(t *testing.T) {
	r := testRegister(t)
	draft := Entry{
		Point:       "etp-outlet",
		ReadingDate: MustParseDate("2026-12-02"),
		Operator:    "S. Kumar",
		Readings:    []Reading{{Quantity: PH, Value: MustParseDecimal("7.2")}},
		// A caller trying to make a back-filled entry look same-day.
		RecordedAt: at("2026-12-02", 9),
	}
	e, err := r.Append(draft, at("2026-12-20", 17))
	if err != nil {
		t.Fatal(err)
	}
	if !e.RecordedAt.Equal(at("2026-12-20", 17)) {
		t.Fatalf("recorded at %s — the caller's own time was used", e.RecordedAt)
	}
	if !e.LoggedLate() || e.LateDays() != 18 {
		t.Fatalf("the entry is not marked late: %v / %d", e.LoggedLate(), e.LateDays())
	}
}

func TestAReadingDateInTheFutureIsRefused(t *testing.T) {
	r := testRegister(t)
	_, err := r.Append(Entry{
		Point:       "etp-outlet",
		ReadingDate: MustParseDate("2026-12-11"),
		Operator:    "S. Kumar",
		Readings:    []Reading{{Quantity: PH, Value: MustParseDecimal("7.2")}},
	}, at("2026-12-10", 9))
	if err == nil {
		t.Fatal("a reading dated tomorrow was accepted")
	}
	if !strings.Contains(err.Error(), "future") {
		t.Errorf("error = %v", err)
	}
}

// ---------- corrections ----------

func TestACorrectionIsANewSupersedingEntryAndBothStay(t *testing.T) {
	r := testRegister(t)
	first := logDay(t, r, "2026-12-01", "2026-12-01", "9.80", "410.000", "2100")

	corrected, err := r.Append(Entry{
		Point:       "etp-outlet",
		ReadingDate: MustParseDate("2026-12-01"),
		Operator:    "S. Kumar",
		Readings:    []Reading{{Quantity: PH, Value: MustParseDecimal("7.80")}},
		Supersedes:  first.Seq,
		Reason:      "probe read 9.80 against a 7.80 buffer check; probe recalibrated and the sheet re-read",
	}, at("2026-12-01", 16))
	if err != nil {
		t.Fatalf("correction refused: %v", err)
	}

	if len(r.Entries) != 2 {
		t.Fatalf("entries = %d — the original must stay in the register", len(r.Entries))
	}
	rows, summary, err := r.Days("etp-outlet", MustParseDate("2026-12-01"), MustParseDate("2026-12-01"), MustParseDate("2026-12-01"))
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if row.Entry.Seq != corrected.Seq {
		t.Fatalf("the day shows entry %d, want the correction %d", row.Entry.Seq, corrected.Seq)
	}
	if len(row.Superseded) != 1 || row.Superseded[0].Seq != first.Seq {
		t.Fatalf("the superseded original is not carried on the row: %+v", row.Superseded)
	}
	if summary.Corrections != 1 {
		t.Fatalf("corrections = %d, want 1", summary.Corrections)
	}
	if !r.Verify().OK {
		t.Fatal("the chain broke across a correction")
	}
}

func TestACorrectionNeedsAReasonAndTheRightEntry(t *testing.T) {
	r := testRegister(t)
	first := logDay(t, r, "2026-12-01", "2026-12-01", "9.80", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-02", "7.10", "402.000", "2050")

	base := func() Entry {
		return Entry{
			Point:       "etp-outlet",
			ReadingDate: MustParseDate("2026-12-01"),
			Operator:    "S. Kumar",
			Readings:    []Reading{{Quantity: PH, Value: MustParseDecimal("7.80")}},
			Supersedes:  first.Seq,
			Reason:      "probe recalibrated",
		}
	}

	noReason := base()
	noReason.Reason = ""
	if _, err := r.Append(noReason, at("2026-12-01", 16)); err == nil {
		t.Error("a correction with no reason was accepted")
	}

	wrongDay := base()
	wrongDay.ReadingDate = MustParseDate("2026-12-02")
	if _, err := r.Append(wrongDay, at("2026-12-02", 16)); err == nil {
		t.Error("a correction was accepted against a different reading date")
	}

	noSuchEntry := base()
	noSuchEntry.Supersedes = 99
	if _, err := r.Append(noSuchEntry, at("2026-12-01", 16)); err == nil {
		t.Error("a correction was accepted against an entry that does not exist")
	}

	reasonWithoutCorrection := base()
	reasonWithoutCorrection.Supersedes = 0
	if _, err := r.Append(reasonWithoutCorrection, at("2026-12-01", 16)); err == nil {
		t.Error("a reason was accepted on an entry that corrects nothing")
	}

	// The real correction goes through, and then the original cannot be
	// corrected a second time — the current reading is what gets corrected.
	if _, err := r.Append(base(), at("2026-12-01", 16)); err != nil {
		t.Fatalf("the correction itself was refused: %v", err)
	}
	if _, err := r.Append(base(), at("2026-12-01", 17)); err == nil {
		t.Error("the same entry was corrected twice")
	}
}

// ---------- append refuses what cannot be a reading ----------

func TestAppendRefusesImpossibleAndIncompleteEntries(t *testing.T) {
	r := testRegister(t)
	good := func() Entry {
		return Entry{
			Point:       "etp-outlet",
			ReadingDate: MustParseDate("2026-12-01"),
			Operator:    "S. Kumar",
			Readings:    []Reading{{Quantity: PH, Value: MustParseDecimal("7.2")}},
		}
	}
	cases := []struct {
		name  string
		build func() Entry
		want  string
	}{
		{"no monitoring point", func() Entry { e := good(); e.Point = ""; return e }, "no monitoring point"},
		{"unknown monitoring point", func() Entry { e := good(); e.Point = "nowhere"; return e }, "no monitoring point"},
		{"no reading date", func() Entry { e := good(); e.ReadingDate = Date{}; return e }, "which day"},
		{"no operator", func() Entry { e := good(); e.Operator = ""; return e }, "who recorded"},
		{"no readings", func() Entry { e := good(); e.Readings = nil; return e }, "at least one reading"},
		{"pH above the scale", func() Entry {
			e := good()
			e.Readings = []Reading{{Quantity: PH, Value: MustParseDecimal("15")}}
			return e
		}, "0 to 14"},
		{"negative flow", func() Entry {
			e := good()
			e.Readings = []Reading{{Quantity: Flow, Value: MustParseDecimal("-5")}}
			return e
		}, "negative"},
		{"unknown parameter", func() Entry {
			e := good()
			e.Readings = []Reading{{Quantity: Quantity("cod"), Value: MustParseDecimal("250")}}
			return e
		}, "not a parameter"},
		{"the same parameter twice", func() Entry {
			e := good()
			e.Readings = []Reading{
				{Quantity: PH, Value: MustParseDecimal("7.2")},
				{Quantity: PH, Value: MustParseDecimal("9.9")},
			}
			return e
		}, "twice"},
	}
	for _, c := range cases {
		_, err := r.Append(c.build(), at("2026-12-01", 9))
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not mention %q", c.name, err, c.want)
		}
	}
	if len(r.Entries) != 0 {
		t.Fatalf("%d refused entries reached the register", len(r.Entries))
	}
}

func TestDaysRefusesASpanItCannotAnswer(t *testing.T) {
	r := testRegister(t)
	if _, _, err := r.Days("nowhere", MustParseDate("2026-12-01"), MustParseDate("2026-12-02"), MustParseDate("2026-12-02")); err == nil {
		t.Error("a span was built for a point that does not exist")
	}
	if _, _, err := r.Days("etp-outlet", MustParseDate("2026-12-02"), MustParseDate("2026-12-01"), MustParseDate("2026-12-02")); err == nil {
		t.Error("a backwards span was accepted")
	}
	if _, _, err := r.Days("etp-outlet", Date{}, MustParseDate("2026-12-01"), MustParseDate("2026-12-02")); err == nil {
		t.Error("a span with no start was accepted")
	}
	if _, _, err := r.Days("etp-outlet", MustParseDate("2024-01-01"), MustParseDate("2026-12-01"), MustParseDate("2026-12-02")); err == nil {
		t.Error("a span of years was accepted")
	}
}

// ---------- points, limits, consents ----------

func TestAPointWithReadingsStays(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	if err := r.RemovePoint("etp-outlet"); err == nil {
		t.Fatal("a monitoring point with readings against it was deleted")
	}
	if err := r.PutPoint(Point{ID: "spare", Label: "Spare"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RemovePoint("spare"); err != nil {
		t.Fatalf("an unused point could not be removed: %v", err)
	}
}

func TestPointValidation(t *testing.T) {
	r := New()
	for _, p := range []Point{
		{ID: "", Label: "No identifier"},
		{ID: "has space|bar", Label: "Bad identifier"},
		{ID: "ok", Label: ""},
		{ID: "ok", Label: "Backwards", LoggingFrom: MustParseDate("2026-12-01"), LoggingTo: MustParseDate("2026-11-01")},
		{ID: "ok", Label: "Unknown parameter", Required: []Quantity{Quantity("cod")}},
	} {
		if err := r.PutPoint(p); err == nil {
			t.Errorf("point %+v was accepted", p)
		}
	}
}

func TestChangingALimitClearsItsConfirmation(t *testing.T) {
	r := testRegister(t)
	limit, err := r.PutLimit(Limit{
		Point: "etp-outlet", Quantity: PH, Bound: Maximum,
		Value: MustParseDecimal("9.00"), ConsentRef: "TNPCB/CTO/2026/0001", Clause: "condition 3(a)",
	})
	if err != nil {
		t.Fatal(err)
	}
	if limit.Confirmed {
		t.Fatal("a limit was shipped confirmed")
	}
	if _, err := r.ConfirmLimit(limit.ID, "M. Raja, works manager", at("2026-12-01", 10)); err != nil {
		t.Fatal(err)
	}
	stored, _ := r.Limit(limit.ID)
	if !stored.Confirmed || stored.ConfirmedBy == "" {
		t.Fatalf("confirmation did not stick: %+v", stored)
	}

	changed := stored
	changed.Value = MustParseDecimal("9.50")
	if _, err := r.PutLimit(changed); err != nil {
		t.Fatal(err)
	}
	after, _ := r.Limit(limit.ID)
	if after.Confirmed {
		t.Fatal("a changed figure kept somebody else's confirmation")
	}
	if after.ConfirmedBy != "" || !after.ConfirmedAt.IsZero() {
		t.Fatalf("stale confirmation details left behind: %+v", after)
	}
}

func TestAConfirmedLimitIsNotDeleted(t *testing.T) {
	r := testRegister(t)
	limit, err := r.PutLimit(Limit{Point: "etp-outlet", Quantity: TDS, Bound: Maximum, Value: MustParseDecimal("2100"), ConsentRef: "TNPCB/CTO/2026/0001"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveLimit(limit.ID); err != nil {
		t.Fatalf("an unconfirmed limit could not be removed: %v", err)
	}
	limit, err = r.PutLimit(Limit{Point: "etp-outlet", Quantity: TDS, Bound: Maximum, Value: MustParseDecimal("2100"), ConsentRef: "TNPCB/CTO/2026/0001"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmLimit(limit.ID, "M. Raja", at("2026-12-01", 10)); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveLimit(limit.ID); err == nil {
		t.Fatal("a confirmed limit was deleted; past verdicts were given against it")
	}
}

func TestLimitValidation(t *testing.T) {
	r := testRegister(t)
	for _, l := range []Limit{
		{Point: "etp-outlet", Quantity: PH, Bound: Maximum, Value: MustParseDecimal("9")},                                 // no consent reference
		{Point: "etp-outlet", Quantity: PH, Bound: Maximum, Value: MustParseDecimal("20"), ConsentRef: "X"},               // impossible pH
		{Point: "etp-outlet", Quantity: Quantity("cod"), Bound: Maximum, Value: MustParseDecimal("250"), ConsentRef: "X"}, // unknown parameter
		{Point: "etp-outlet", Quantity: PH, Bound: Bound("about"), Value: MustParseDecimal("9"), ConsentRef: "X"},         // not a bound
		{Point: "nowhere", Quantity: PH, Bound: Maximum, Value: MustParseDecimal("9"), ConsentRef: "X"},                   // unknown point
		{Point: "etp-outlet", Quantity: Flow, Bound: Maximum, Value: MustParseDecimal("-1"), ConsentRef: "X"},             // negative cap
	} {
		if _, err := r.PutLimit(l); err == nil {
			t.Errorf("limit %+v was accepted", l)
		}
	}
	if _, err := ParseBound("maximum"); err == nil {
		t.Error("ParseBound accepted a value the form does not send")
	}
}

func TestConsentRecordsAndLapsing(t *testing.T) {
	r := New()
	if err := r.PutConsent(Consent{Reference: "TNPCB/HW/2026/0001", Kind: ConsentHazWaste, ValidFrom: MustParseDate("2026-04-01"), ValidTo: MustParseDate("2026-12-05")}); err != nil {
		t.Fatal(err)
	}
	c := r.Consents[0]
	if !c.LapsedOn(MustParseDate("2026-12-06")) {
		t.Error("a consent that ran out on the 5th is not lapsed on the 6th")
	}
	if c.LapsedOn(MustParseDate("2026-12-05")) {
		t.Error("a consent is valid through the whole of its last day")
	}
	// No validity date recorded is never reported as lapsed: the tool does not
	// invent a validity period.
	open := Consent{Reference: "X", Kind: ConsentHazWaste}
	if open.LapsedOn(MustParseDate("2030-01-01")) {
		t.Error("a consent with no recorded expiry was reported as lapsed")
	}

	for _, bad := range []Consent{
		{Reference: "", Kind: ConsentCTO},
		{Reference: "X", Kind: "licence"},
		{Reference: "X", Kind: ConsentCTO, ValidFrom: MustParseDate("2026-12-01"), ValidTo: MustParseDate("2026-11-01")},
		{Reference: "X", Kind: ConsentHazWaste, UntilCancelled: true},
		{Reference: "X", Kind: ConsentCTO, UntilCancelled: true, ValidTo: MustParseDate("2030-01-01")},
	} {
		if err := r.PutConsent(bad); err == nil {
			t.Errorf("consent %+v was accepted", bad)
		}
	}
	until := Consent{Reference: "TNPCB/CTO/2026/0002", Kind: ConsentCTO, ValidFrom: MustParseDate("2026-03-01"), UntilCancelled: true}
	if err := r.PutConsent(until); err != nil {
		t.Fatal(err)
	}
	if until.LapsedOn(MustParseDate("2040-01-01")) || until.DatePassedOn(MustParseDate("2040-01-01")) {
		t.Error("a consent valid until cancelled ran out")
	}
	if err := r.RemoveConsent("nope"); err == nil {
		t.Error("removing a consent that does not exist did not fail")
	}
}

func TestNormaliseRestoresOrderAndEmptySlices(t *testing.T) {
	r := &Register{Entries: []Entry{{Seq: 2}, {Seq: 1}}}
	r.Normalise()
	if r.SchemaVersion != SchemaVersion {
		t.Errorf("schema version = %d", r.SchemaVersion)
	}
	if r.Entries[0].Seq != 1 || r.Entries[1].Seq != 2 {
		t.Error("entries were not put back in sequence order")
	}
	if r.Points == nil || r.Limits == nil || r.Consents == nil {
		t.Error("nil slices were left nil, which would serialise as null")
	}
	if r.Entries[0].Readings == nil {
		t.Error("nil readings were left nil")
	}
}

func datesToStrings(dates []Date) []string {
	out := make([]string, 0, len(dates))
	for _, d := range dates {
		out = append(out, d.String())
	}
	return out
}
