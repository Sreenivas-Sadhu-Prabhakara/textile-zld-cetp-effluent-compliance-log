package effluent

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CanonicalV1 is the version tag of the canonical form entries are hashed
// under. It is stored on every entry.
//
// Without a version tag on the record, adding a field to Entry in a later build
// would change the canonical form and make every chain written by this build
// verify as broken — the register would accuse its own owner of tampering after
// an upgrade. With the tag, a later build keeps hashing v1 entries the v1 way,
// and an entry written under a version this build does not know is reported as
// one it cannot verify, never as one that is broken.
const CanonicalV1 = "zld-entry-v1"

// genesisHash is the previous-hash of the first entry in a chain.
const genesisHash = "genesis"

// Reading is one measured value inside a day's entry.
type Reading struct {
	Quantity Quantity `json:"quantity"`
	Value    Decimal  `json:"value"`
	// Unit is stored alongside the value, not derived at display time, so an
	// export opened in five years still carries the unit the number was in.
	Unit string `json:"unit"`
}

// Entry is one recorded observation at one monitoring point on one day.
//
// The register is append-only. There is no method on this package, and no route
// on the server, that edits or deletes an entry. A correction is a new entry
// that names the one it supersedes and says why, and both stay in the register
// and in every export.
type Entry struct {
	Seq int `json:"seq"`
	// Version is the canonical form this entry's hash was computed under.
	Version string `json:"version"`
	Point   string `json:"point"`
	// ReadingDate is the day the operator asserts the reading was taken on. It
	// is theirs to type and this tool cannot check it.
	ReadingDate Date `json:"readingDate"`
	// SampleTime is the clock time written on the sheet, free text, optional.
	SampleTime string    `json:"sampleTime"`
	Readings   []Reading `json:"readings"`
	// MeterNote carries the totaliser figures a flow meter or a CETP inlet
	// meter shows, in the operator's own words.
	MeterNote string `json:"meterNote"`
	Operator  string `json:"operator"`
	Remark    string `json:"remark"`
	// Supersedes is the sequence number of the entry this one corrects, or 0.
	Supersedes int    `json:"supersedes"`
	Reason     string `json:"reason"`
	// RecordedAt is when this entry was written, taken from the clock inside
	// the append path. A value sent by a caller is ignored. This is the field
	// that makes back-filling visible: an entry whose recording day is after
	// its reading date is marked as logged late everywhere it appears.
	RecordedAt time.Time `json:"recordedAt"`
	PrevHash   string    `json:"prevHash"`
	Hash       string    `json:"hash"`
}

// RecordedOn is the calendar day the entry was written on, read in the
// recording clock's own offset.
func (e Entry) RecordedOn() Date { return DateOf(e.RecordedAt) }

// LateDays is how many days after the asserted reading date the entry was
// actually written. Zero or negative means it was logged on the day or before
// the day it claims.
func (e Entry) LateDays() int {
	if e.RecordedAt.IsZero() || e.ReadingDate.Zero() {
		return 0
	}
	return e.RecordedOn().DaysSince(e.ReadingDate)
}

// LoggedLate reports whether this reading was written after the day it says it
// was taken on. Back-filling a missed log is the integrity problem this
// register has — the consequence of a gap is being sealed overnight, so the
// incentive to fill one in afterwards is large. The tool does not stop a
// late entry; it marks it, on the register and in every export.
func (e Entry) LoggedLate() bool { return e.LateDays() > 0 }

// Reading returns the value recorded for a quantity, if any.
func (e Entry) Reading(q Quantity) (Reading, bool) {
	for _, r := range e.Readings {
		if r.Quantity == q {
			return r, true
		}
	}
	return Reading{}, false
}

// canonicalV1 renders the entry as the exact bytes its hash is taken over.
//
// Every field that an inspector could be misled by is in here. The form is
// line-per-field with an explicit key, so a value containing a separator cannot
// be rearranged into a different entry that hashes the same. Newlines inside
// free text are escaped for the same reason.
func canonicalV1(e Entry) string {
	var b strings.Builder
	b.WriteString(CanonicalV1)
	b.WriteString("\n")
	write := func(key, value string) {
		b.WriteString(key)
		b.WriteString("=")
		b.WriteString(strings.ReplaceAll(strings.ReplaceAll(value, "\\", `\\`), "\n", `\n`))
		b.WriteString("\n")
	}
	write("seq", strconv.Itoa(e.Seq))
	write("point", e.Point)
	write("readingDate", e.ReadingDate.String())
	write("sampleTime", e.SampleTime)
	for _, r := range e.Readings {
		write("reading", string(r.Quantity)+"|"+r.Value.String()+"|"+r.Unit)
	}
	write("meterNote", e.MeterNote)
	write("operator", e.Operator)
	write("remark", e.Remark)
	write("supersedes", strconv.Itoa(e.Supersedes))
	write("reason", e.Reason)
	write("recordedAt", e.RecordedAt.Format(time.RFC3339Nano))
	return b.String()
}

// hashEntry chains the entry to the one before it. An entry under a canonical
// version this build does not know cannot be hashed, and says so.
func hashEntry(e Entry) (string, error) {
	if e.Version != CanonicalV1 {
		return "", fmt.Errorf("entry %d was written under canonical form %q, which this build does not know", e.Seq, e.Version)
	}
	sum := sha256.Sum256([]byte(e.PrevHash + "\n" + canonicalV1(e)))
	return hex.EncodeToString(sum[:]), nil
}

// VerifyResult is the outcome of re-walking the chain.
type VerifyResult struct {
	Checked int `json:"checked"`
	// OK is true only when every entry this build can verify hashes to what is
	// stored and links to the entry before it. It is NOT a claim about entries
	// written under a canonical form this build does not know: those are
	// counted separately and the message says so.
	OK bool `json:"ok"`
	// BreakSeq is the sequence number of the first entry that does not match,
	// or 0 when nothing is broken.
	BreakSeq int `json:"breakSeq"`
	// Problem says what went wrong at BreakSeq, in the operator's terms.
	Problem string `json:"problem"`
	// Unverifiable lists the sequence numbers written under a canonical form
	// this build does not know. They are not broken; they cannot be checked
	// here.
	Unverifiable []int  `json:"unverifiable"`
	Summary      string `json:"summary"`
}

// Verify re-walks the hash chain and names the entry where it breaks.
//
// It recomputes each entry's hash from its stored content and the previous
// entry's stored hash. A changed value, a changed date, a changed recording
// time or a removed entry all show up, and the result names the first sequence
// number that does not match rather than just saying something is wrong.
func Verify(entries []Entry) VerifyResult {
	out := VerifyResult{OK: true, Unverifiable: []int{}}
	prev := genesisHash
	for i, e := range entries {
		out.Checked++
		expectedSeq := i + 1
		if e.Seq != expectedSeq {
			out.OK = false
			out.BreakSeq = e.Seq
			out.Problem = fmt.Sprintf("entry %d is in position %d of the register: an entry has been removed or reordered", e.Seq, expectedSeq)
			out.Summary = out.Problem
			return out
		}
		if e.PrevHash != prev {
			out.OK = false
			out.BreakSeq = e.Seq
			out.Problem = fmt.Sprintf("entry %d does not link to entry %d: its previous-hash is not that entry's hash", e.Seq, e.Seq-1)
			out.Summary = out.Problem
			return out
		}
		if e.Version != CanonicalV1 {
			// Not broken — unknown. Carry on from the stored hash so the rest
			// of the chain can still be checked.
			out.Unverifiable = append(out.Unverifiable, e.Seq)
			prev = e.Hash
			continue
		}
		recomputed, err := hashEntry(e)
		if err != nil {
			out.Unverifiable = append(out.Unverifiable, e.Seq)
			prev = e.Hash
			continue
		}
		if recomputed != e.Hash {
			out.OK = false
			out.BreakSeq = e.Seq
			out.Problem = fmt.Sprintf("entry %d has been changed since it was written: its content no longer hashes to the hash stored with it", e.Seq)
			out.Summary = out.Problem
			return out
		}
		prev = e.Hash
	}
	switch {
	case out.Checked == 0:
		out.Summary = "the register is empty, so there is no chain to verify"
	case len(out.Unverifiable) == 0:
		out.Summary = fmt.Sprintf("all %d entries hash to what is stored with them and link to the entry before them", out.Checked)
	default:
		out.Summary = fmt.Sprintf("%d of %d entries verify; %d cannot be verified by this build because they were written under a canonical form it does not know (sequence %s)",
			out.Checked-len(out.Unverifiable), out.Checked, len(out.Unverifiable), joinInts(out.Unverifiable))
	}
	return out
}

func joinInts(values []int) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, strconv.Itoa(v))
	}
	return strings.Join(parts, ", ")
}

// sortReadings puts a day's readings in a fixed order, so the canonical form
// does not depend on the order a form happened to submit its fields in.
func sortReadings(readings []Reading) {
	order := map[Quantity]int{}
	for i, p := range parameters {
		order[p.Quantity] = i
	}
	rank := func(q Quantity) int {
		if i, ok := order[q]; ok {
			return i
		}
		return len(parameters)
	}
	sort.SliceStable(readings, func(i, j int) bool {
		return rank(readings[i].Quantity) < rank(readings[j].Quantity)
	})
}
