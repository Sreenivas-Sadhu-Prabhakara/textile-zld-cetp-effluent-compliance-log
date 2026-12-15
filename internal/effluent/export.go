package effluent

// THIS FILE IS THE ONLY PLACE THE EXPORT LAYOUT IS DEFINED.
//
// WHAT THIS LAYOUT IS, AND WHAT IT IS NOT
//
// The columns below are THIS TOOL'S OWN WORKING LAYOUT for a daily effluent
// register. They are not a prescribed form and this tool does not claim they
// are. We could not source a single published column layout that every State
// Pollution Control Board and every CETP asks a member unit for: the daily
// register is normally kept in the format the board's inspecting officer or the
// CETP's agreement asks for, which differs by board, by cluster and by the
// conditions in the unit's own consent.
//
// So the layout is a starting point, it says so on its own first line, and it
// must be checked against what your own SPCB or CETP actually requires before
// anything produced by it is presented as the unit's register.
//
// Anyone changing a column changes it here and nowhere else.

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// LayoutNotice is printed on the export itself, in the interface and in the
// README and documentation site. It is deliberately the first thing in the
// file, above the column headings, so it cannot be separated from the data.
const LayoutNotice = "LAYOUT NOTICE: these columns are this tool's own working layout for a daily effluent register, not a prescribed form. Check them against what your State Pollution Control Board or CETP actually requires before presenting this as the unit's register."

// ExportColumns is the layout. One row per day per monitored parameter, plus a
// row for every day with no reading at all.
var ExportColumns = []string{
	"Reading date",
	"Day status",
	"Monitoring point",
	"Monitoring point name",
	"Parameter",
	"Value",
	"Unit",
	"Limit",
	"Limit bound",
	"Limit confirmed",
	"Consent reference",
	"Consent clause",
	"Verdict",
	"Finding",
	"Logged late",
	"Days late",
	"Recorded at",
	"Sample time",
	"Entry no.",
	"Supersedes entry",
	"Correction reason",
	"Recorded by",
	"Meter note",
	"Remark",
	"Canonical form",
	"Entry hash",
}

// ExportOptions carries what the heading block prints.
type ExportOptions struct {
	Unit       UnitDetails
	PointLabel string
	Generated  time.Time
}

// WriteRegisterCSV writes the register view out in this tool's own layout.
//
// Three things are deliberate. A day with no reading gets its own row reading
// MISSING, so a gap is a line in the file rather than a line absent from it.
// A reading written after the day it claims is marked late on every one of its
// rows. And when any limit used is unconfirmed, or any day is missing, the file
// is stamped DRAFT in its heading block.
func WriteRegisterCSV(w io.Writer, rows []DayRow, summary Summary, unconfirmed []Limit, opts ExportOptions) error {
	out := csv.NewWriter(w)

	draft := summary.Missing > 0 || summary.Unconfirmed > 0 || len(unconfirmed) > 0
	stamp := "FINAL"
	if draft {
		stamp = "DRAFT — NOT FOR FILING"
	}

	heading := [][]string{
		{LayoutNotice},
		{"Status", stamp},
	}
	if draft {
		reasons := []string{}
		if summary.Missing > 0 {
			reasons = append(reasons, fmt.Sprintf("%d day(s) in this span have no reading recorded", summary.Missing))
		}
		if summary.Unconfirmed > 0 {
			reasons = append(reasons, fmt.Sprintf("%d logged day(s) have no verdict because a limit is not confirmed against the consent document", summary.Unconfirmed))
		}
		if len(unconfirmed) > 0 {
			refs := make([]string, 0, len(unconfirmed))
			for _, l := range unconfirmed {
				refs = append(refs, l.ID)
			}
			reasons = append(reasons, "limits still unconfirmed: "+strings.Join(refs, ", "))
		}
		heading = append(heading, []string{"Why it is a draft", strings.Join(reasons, "; ")})
	}
	heading = append(heading,
		[]string{"Unit", opts.Unit.Name},
		[]string{"Cluster", opts.Unit.Cluster},
		[]string{"CETP", opts.Unit.CETP},
		[]string{"Pollution control board", opts.Unit.Board},
		[]string{"Monitoring point", summary.Point + " — " + opts.PointLabel},
		[]string{"Span", summary.From.String() + " to " + summary.To.String()},
		[]string{"Days in span", strconv.Itoa(summary.Days)},
		[]string{"Days with NO reading recorded", strconv.Itoa(summary.Missing)},
		[]string{"Days logged", strconv.Itoa(summary.Logged)},
		[]string{"Days not required", strconv.Itoa(summary.NotRequired)},
		[]string{"Readings logged after their reading date", strconv.Itoa(summary.LoggedLate)},
		[]string{"Corrections superseding an earlier reading", strconv.Itoa(summary.Corrections)},
		[]string{"Days with an excursion against a confirmed limit", strconv.Itoa(summary.Excursions)},
		[]string{"Days with no verdict (limit unconfirmed)", strconv.Itoa(summary.Unconfirmed)},
		[]string{"Generated", opts.Generated.Round(0).Format(time.RFC3339)},
		[]string{},
	)
	// Every line is padded to the column count so the file is strictly
	// rectangular CSV: a reader that insists on a constant field count still
	// opens it, heading block and all.
	for _, line := range heading {
		if err := out.Write(pad(line)); err != nil {
			return err
		}
	}

	if err := out.Write(ExportColumns); err != nil {
		return err
	}
	for _, row := range rows {
		for _, line := range exportRows(row, opts.PointLabel) {
			if err := out.Write(line); err != nil {
				return err
			}
		}
	}
	out.Flush()
	return out.Error()
}

// pad widens a heading line to the full column count.
func pad(line []string) []string {
	if len(line) >= len(ExportColumns) {
		return line
	}
	out := make([]string, len(ExportColumns))
	copy(out, line)
	return out
}

// exportRows turns one day into its lines: one per flag on a logged day, one
// loud line on a missing day.
func exportRows(row DayRow, pointLabel string) [][]string {
	yesNo := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}

	if row.Status != StatusLogged {
		finding := "NO READING RECORDED FOR THIS DAY"
		status := "MISSING"
		if row.Status == StatusNotRequired {
			status = "not required"
			finding = "No reading required: " + row.Why
		}
		line := make([]string, len(ExportColumns))
		line[0] = row.Date.String()
		line[1] = status
		line[2] = row.Point
		line[3] = pointLabel
		line[12] = strings.ToUpper(string(row.Verdict))
		line[13] = finding
		return [][]string{line}
	}

	e := row.Entry
	lines := [][]string{}
	for _, f := range row.Flags {
		line := make([]string, len(ExportColumns))
		line[0] = row.Date.String()
		line[1] = "logged"
		line[2] = row.Point
		line[3] = pointLabel
		line[4] = f.QuantityLabel
		line[5] = f.Value.String()
		line[6] = f.Unit
		if f.HasLimit {
			line[7] = f.Limit.String()
			line[8] = f.Bound.Label()
			line[9] = yesNo(f.Confirmed)
			line[10] = f.ConsentRef
			line[11] = f.Clause
		} else {
			line[9] = "no limit recorded"
		}
		line[12] = strings.ToUpper(string(f.Verdict))
		line[13] = f.Rule
		line[14] = yesNo(row.LoggedLate)
		line[15] = strconv.Itoa(row.LateDays)
		line[16] = e.RecordedAt.Round(0).Format(time.RFC3339)
		line[17] = e.SampleTime
		line[18] = strconv.Itoa(e.Seq)
		if e.Supersedes != 0 {
			line[19] = strconv.Itoa(e.Supersedes)
		}
		line[20] = e.Reason
		line[21] = e.Operator
		line[22] = e.MeterNote
		line[23] = e.Remark
		line[24] = e.Version
		line[25] = e.Hash
		lines = append(lines, line)
	}

	// A corrected reading stays in the file. An inspector reconciling the
	// register has to be able to see what was first written and what replaced
	// it; a correction that vanishes is indistinguishable from a back-filled
	// original.
	for _, old := range row.Superseded {
		for _, reading := range old.Readings {
			line := make([]string, len(ExportColumns))
			line[0] = old.ReadingDate.String()
			line[1] = "superseded"
			line[2] = old.Point
			line[3] = pointLabel
			line[4] = reading.Quantity.Label()
			line[5] = reading.Value.String()
			line[6] = reading.Unit
			line[12] = "SUPERSEDED"
			line[13] = "This reading was corrected by a later entry and is kept for the record."
			line[14] = yesNo(old.LoggedLate())
			line[15] = strconv.Itoa(old.LateDays())
			line[16] = old.RecordedAt.Round(0).Format(time.RFC3339)
			line[17] = old.SampleTime
			line[18] = strconv.Itoa(old.Seq)
			line[21] = old.Operator
			line[22] = old.MeterNote
			line[23] = old.Remark
			line[24] = old.Version
			line[25] = old.Hash
			lines = append(lines, line)
		}
	}
	return lines
}
