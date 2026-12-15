package effluent

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func exportFor(t *testing.T, r *Register, from, to, today string) (string, [][]string) {
	t.Helper()
	rows, summary, err := r.Days("etp-outlet", MustParseDate(from), MustParseDate(to), MustParseDate(today))
	if err != nil {
		t.Fatal(err)
	}
	point, _ := r.Point("etp-outlet")
	var buf bytes.Buffer
	err = WriteRegisterCSV(&buf, rows, summary, r.UnconfirmedLimits(), ExportOptions{
		Unit:       r.Unit,
		PointLabel: point.Label,
		Generated:  time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("WriteRegisterCSV: %v", err)
	}
	text := buf.String()
	records, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil {
		t.Fatalf("the export is not readable CSV: %v", err)
	}
	return text, records
}

func TestTheExportCarriesTheLayoutNoticeOnItsFirstLine(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	text, records := exportFor(t, r, "2026-12-01", "2026-12-01", "2026-12-01")

	if !strings.HasPrefix(records[0][0], "LAYOUT NOTICE") {
		t.Fatalf("the first line of the export is %q", records[0][0])
	}
	for _, want := range []string{"this tool's own working layout", "not a prescribed form", "State Pollution Control Board or CETP"} {
		if !strings.Contains(text, want) {
			t.Errorf("the export does not say %q", want)
		}
	}
}

func TestAMissingDayIsALineInTheExportNotAnAbsentLine(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-03", "2026-12-03", "7.30", "405.000", "2120")
	text, records := exportFor(t, r, "2026-12-01", "2026-12-03", "2026-12-03")

	header := headerIndex(t, records)
	dateCol, statusCol, verdictCol, findingCol := column(t, records[header], "Reading date"), column(t, records[header], "Day status"), column(t, records[header], "Verdict"), column(t, records[header], "Finding")

	var gap []string
	for _, row := range records[header+1:] {
		if row[dateCol] == "2026-12-02" {
			gap = row
		}
	}
	if gap == nil {
		t.Fatal("the day with no reading has no line in the export at all")
	}
	if gap[statusCol] != "MISSING" || gap[verdictCol] != "MISSING" {
		t.Fatalf("the gap line reads %q / %q", gap[statusCol], gap[verdictCol])
	}
	if !strings.Contains(gap[findingCol], "NO READING RECORDED") {
		t.Errorf("the gap line's finding is %q", gap[findingCol])
	}
	// And nothing on that line looks like a measurement.
	valueCol := column(t, records[header], "Value")
	if gap[valueCol] != "" {
		t.Errorf("the gap line carries a value %q — a gap must never read as nought discharge", gap[valueCol])
	}
	if !strings.Contains(text, "Days with NO reading recorded,1") {
		t.Error("the heading block does not count the gap")
	}
}

func TestTheExportIsStampedDraftWhileAnythingIsMissingOrUnconfirmed(t *testing.T) {
	r := testRegister(t)
	limit, err := r.PutLimit(Limit{Point: "etp-outlet", Quantity: PH, Bound: Maximum, Value: MustParseDecimal("9.00"), ConsentRef: "TNPCB/CTO/2026/0001", Clause: "condition 3(a)"})
	if err != nil {
		t.Fatal(err)
	}
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")

	text, _ := exportFor(t, r, "2026-12-01", "2026-12-01", "2026-12-01")
	if !strings.Contains(text, "DRAFT — NOT FOR FILING") {
		t.Fatal("an export resting on an unconfirmed limit is not stamped a draft")
	}
	if !strings.Contains(text, "limits still unconfirmed") {
		t.Error("the export does not say why it is a draft")
	}

	if _, err := r.ConfirmLimit(limit.ID, "M. Raja", at("2026-12-01", 10)); err != nil {
		t.Fatal(err)
	}
	text, _ = exportFor(t, r, "2026-12-01", "2026-12-01", "2026-12-01")
	if strings.Contains(text, "DRAFT") {
		t.Fatal("a complete span with every limit confirmed is still stamped a draft")
	}
	if !strings.Contains(text, "Status,FINAL") {
		t.Error("the export is not stamped final")
	}

	// One missing day is enough to put it back to draft.
	text, _ = exportFor(t, r, "2026-12-01", "2026-12-02", "2026-12-02")
	if !strings.Contains(text, "DRAFT — NOT FOR FILING") {
		t.Fatal("an export with a gap in it is not stamped a draft")
	}
}

func TestALateReadingIsMarkedLateOnEveryLineOfTheExport(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-08", "7.20", "410.000", "2100")
	_, records := exportFor(t, r, "2026-12-01", "2026-12-01", "2026-12-08")

	header := headerIndex(t, records)
	lateCol, daysCol, statusCol := column(t, records[header], "Logged late"), column(t, records[header], "Days late"), column(t, records[header], "Day status")
	lines := 0
	for _, row := range records[header+1:] {
		if row[statusCol] != "logged" {
			continue
		}
		lines++
		if row[lateCol] != "yes" || row[daysCol] != "7" {
			t.Errorf("a line of a late reading reads %q / %q", row[lateCol], row[daysCol])
		}
	}
	if lines != 3 {
		t.Fatalf("logged lines = %d, want one per parameter", lines)
	}
}

func TestACorrectedReadingStaysInTheExport(t *testing.T) {
	r := testRegister(t)
	first := logDay(t, r, "2026-12-01", "2026-12-01", "9.80", "410.000", "2100")
	if _, err := r.Append(Entry{
		Point: "etp-outlet", ReadingDate: MustParseDate("2026-12-01"), Operator: "S. Kumar",
		Readings:   []Reading{{Quantity: PH, Value: MustParseDecimal("7.80")}},
		Supersedes: first.Seq, Reason: "probe recalibrated against buffer",
	}, at("2026-12-01", 16)); err != nil {
		t.Fatal(err)
	}

	_, records := exportFor(t, r, "2026-12-01", "2026-12-01", "2026-12-01")
	header := headerIndex(t, records)
	statusCol, valueCol, reasonCol := column(t, records[header], "Day status"), column(t, records[header], "Value"), column(t, records[header], "Correction reason")

	sawSuperseded, sawReason := false, false
	for _, row := range records[header+1:] {
		if row[statusCol] == "superseded" && row[valueCol] == "9.80" {
			sawSuperseded = true
		}
		if strings.Contains(row[reasonCol], "probe recalibrated") {
			sawReason = true
		}
	}
	if !sawSuperseded {
		t.Error("the reading that was corrected is not in the export")
	}
	if !sawReason {
		t.Error("the reason for the correction is not in the export")
	}
}

func TestTheExportCarriesTheUnitTheHashAndTheCanonicalForm(t *testing.T) {
	r := testRegister(t)
	r.Unit = UnitDetails{Name: "Example Dyeing Works", Cluster: "Tirupur", CETP: "Example CETP", Board: "TNPCB"}
	e := logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	text, records := exportFor(t, r, "2026-12-01", "2026-12-01", "2026-12-01")

	header := headerIndex(t, records)
	unitCol, hashCol, formCol := column(t, records[header], "Unit"), column(t, records[header], "Entry hash"), column(t, records[header], "Canonical form")
	first := records[header+1]
	if first[unitCol] != "m³" && first[column(t, records[header], "Parameter")] == "Flow" {
		t.Errorf("the flow line's unit column reads %q", first[unitCol])
	}
	if first[hashCol] != e.Hash {
		t.Errorf("the entry hash is not on the line: %q", first[hashCol])
	}
	if first[formCol] != CanonicalV1 {
		t.Errorf("the canonical form is not on the line: %q", first[formCol])
	}
	if !strings.Contains(text, "Example Dyeing Works") || !strings.Contains(text, "Tirupur") {
		t.Error("the heading block does not identify the unit")
	}
}

func TestANotRequiredDayIsNotReportedAsAGap(t *testing.T) {
	r := testRegister(t) // logged from 2026-11-01
	_, records := exportFor(t, r, "2026-10-30", "2026-10-31", "2026-12-01")
	header := headerIndex(t, records)
	statusCol, findingCol := column(t, records[header], "Day status"), column(t, records[header], "Finding")
	for _, row := range records[header+1:] {
		if row[statusCol] != "not required" {
			t.Fatalf("a day before the point started logging reads %q", row[statusCol])
		}
		if !strings.Contains(row[findingCol], "No reading required") {
			t.Errorf("finding = %q", row[findingCol])
		}
	}
}

func headerIndex(t *testing.T, records [][]string) int {
	t.Helper()
	for i, row := range records {
		if len(row) == len(ExportColumns) && row[0] == ExportColumns[0] {
			return i
		}
	}
	t.Fatal("the export has no column header row")
	return 0
}

func column(t *testing.T, header []string, name string) int {
	t.Helper()
	for i, cell := range header {
		if cell == name {
			return i
		}
	}
	t.Fatalf("no column %q", name)
	return 0
}
