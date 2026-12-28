package effluent

import "fmt"

// Verdict is what the tool is prepared to say about one reading against one
// limit — or about a day as a whole.
type Verdict string

const (
	// VerdictMissing: no reading was recorded for this day at all. In this
	// register that is not a quiet absence, it is the violation.
	VerdictMissing Verdict = "missing"
	// VerdictExcursion: the reading is outside a limit the operator has
	// confirmed against their consent document.
	VerdictExcursion Verdict = "excursion"
	// VerdictUnconfirmed: a limit is recorded but nobody has confirmed it
	// against the consent document, so this tool gives no verdict at all. It
	// does not say the reading passed and it does not say it failed.
	VerdictUnconfirmed Verdict = "unconfirmed"
	// VerdictNoLimit: no limit is recorded for this parameter at this point,
	// so there is nothing to check the reading against.
	VerdictNoLimit Verdict = "no-limit"
	// VerdictWithin: the reading is inside a confirmed limit.
	VerdictWithin Verdict = "within"
	// VerdictNotRequired: the day is outside the span this point is logged
	// for, or is still in the future.
	VerdictNotRequired Verdict = "not-required"
)

// Severity ranks verdicts so a day can take the worst of its readings.
func (v Verdict) Severity() int {
	switch v {
	case VerdictMissing:
		return 5
	case VerdictExcursion:
		return 4
	case VerdictUnconfirmed:
		return 3
	case VerdictNoLimit:
		return 2
	case VerdictWithin:
		return 1
	default:
		return 0
	}
}

// Label is the short wording shown on a chip.
func (v Verdict) Label() string {
	switch v {
	case VerdictMissing:
		return "MISSING"
	case VerdictExcursion:
		return "EXCURSION"
	case VerdictUnconfirmed:
		return "NO VERDICT — limit unconfirmed"
	case VerdictNoLimit:
		return "no limit recorded"
	case VerdictWithin:
		return "within limit"
	case VerdictNotRequired:
		return "not required"
	default:
		return string(v)
	}
}

// Flag is one reading checked against one limit, with everything an inspector
// or an operator needs to see why the tool said what it said.
//
// It is never a bare yes or no: it names the reading, the limit it was checked
// against, the consent document that limit was read off, and whether anybody
// has confirmed that figure against the document.
type Flag struct {
	Quantity      Quantity `json:"quantity"`
	QuantityLabel string   `json:"quantityLabel"`
	Value         Decimal  `json:"value"`
	Unit          string   `json:"unit"`
	Verdict       Verdict  `json:"verdict"`
	// Set only when a limit was found.
	LimitID    string  `json:"limitId"`
	Bound      Bound   `json:"bound"`
	Limit      Decimal `json:"limit"`
	HasLimit   bool    `json:"hasLimit"`
	ConsentRef string  `json:"consentRef"`
	Clause     string  `json:"clause"`
	Confirmed  bool    `json:"confirmed"`
	// ConsentLapsed is set when the consent document this limit was read off
	// had already run out on the reading date, as far as the operator's own
	// consent records say.
	ConsentLapsed bool `json:"consentLapsed"`
	// ConsentDatePassed is set when the Consent to Operate prints an end date
	// on or after 27 January 2026 that had gone by on the reading date. The
	// limit still applies: since that day a consent runs until cancelled.
	ConsentDatePassed bool `json:"consentDatePassed"`
	// Rule is the whole finding in one sentence.
	Rule string `json:"rule"`
}

// CheckReading evaluates one reading against every limit the operator has
// recorded for that parameter at that point on that day.
//
// Where a limit is not confirmed the verdict is VerdictUnconfirmed and the
// comparison is NOT reported — not as a pass and not as a failure. That is
// deliberate and it is the point: a limit nobody has read back against the
// consent document is not a limit this tool will judge anybody by, in either
// direction.
func CheckReading(limits []Limit, consents []Consent, point string, r Reading, on Date) []Flag {
	label := r.Quantity.Label()
	unit := r.Unit
	if unit == "" {
		unit = r.Quantity.Unit()
	}
	out := []Flag{}
	for _, l := range limits {
		if l.Quantity != r.Quantity || !l.AppliesAt(point, on) {
			continue
		}
		f := Flag{
			Quantity:      r.Quantity,
			QuantityLabel: label,
			Value:         r.Value,
			Unit:          unit,
			LimitID:       l.ID,
			Bound:         l.Bound,
			Limit:         l.Value,
			HasLimit:      true,
			ConsentRef:    l.ConsentRef,
			Clause:        l.Clause,
			Confirmed:     l.Confirmed,
		}
		f.ConsentLapsed, f.ConsentDatePassed = consentStanding(consents, l.ConsentRef, on)
		switch {
		case !l.Confirmed:
			f.Verdict = VerdictUnconfirmed
		case l.Bound == Maximum && r.Value.Cmp(l.Value) > 0:
			f.Verdict = VerdictExcursion
		case l.Bound == Minimum && r.Value.Cmp(l.Value) < 0:
			f.Verdict = VerdictExcursion
		default:
			f.Verdict = VerdictWithin
		}
		f.Rule = ruleSentence(f)
		out = append(out, f)
	}
	if len(out) == 0 {
		f := Flag{
			Quantity:      r.Quantity,
			QuantityLabel: label,
			Value:         r.Value,
			Unit:          unit,
			Verdict:       VerdictNoLimit,
		}
		f.Rule = ruleSentence(f)
		out = append(out, f)
	}
	return out
}

func consentStanding(consents []Consent, reference string, on Date) (lapsed, datePassed bool) {
	for _, c := range consents {
		if c.Reference == reference {
			return c.LapsedOn(on), c.DatePassedOn(on)
		}
	}
	return false, false
}

// ruleSentence writes the finding out in full. Every branch names the reading;
// every branch that has a limit names the limit, the consent reference and
// whether that limit is confirmed.
func ruleSentence(f Flag) string {
	reading := f.QuantityLabel + " " + f.Value.String()
	if f.Unit != "" {
		reading += " " + f.Unit
	}
	if !f.HasLimit {
		return fmt.Sprintf("%s recorded. No %s limit is recorded for this monitoring point, so this tool has nothing to check it against — it is NOT a finding that the reading is within consent. Enter the condition from your own Consent to Operate.",
			reading, f.QuantityLabel)
	}
	limit := f.Bound.Label() + " " + f.Limit.String()
	if f.Unit != "" {
		limit += " " + f.Unit
	}
	cite := "Consent to Operate " + f.ConsentRef
	if f.Clause != "" {
		cite += ", " + f.Clause
	}
	lapsed := ""
	if f.ConsentLapsed {
		lapsed = " That consent had already run out on this reading date according to your own consent records, so the limit itself may no longer be the one that applies."
	}
	if f.ConsentDatePassed {
		lapsed = " The end date printed on that consent had passed on this reading date. Since 27 January 2026 a Consent to Operate stays valid until cancelled (" + CTORuleSource + "), so this limit still applies until the Board amends or cancels the consent — confirm with the Board."
	}
	switch f.Verdict {
	case VerdictUnconfirmed:
		return fmt.Sprintf("%s recorded. A %s of %s is recorded from %s, but that figure is NOT CONFIRMED against the consent document, so this tool gives no verdict — neither within limit nor an excursion. Confirm the figure to get a verdict.%s",
			reading, f.Bound.Label(), f.Limit.String()+unitSuffix(f.Unit), cite, lapsed)
	case VerdictExcursion:
		return fmt.Sprintf("EXCURSION: %s is outside the %s from %s. That limit is CONFIRMED against the consent document.%s",
			reading, limit, cite, lapsed)
	default:
		return fmt.Sprintf("%s is within the %s from %s. That limit is CONFIRMED against the consent document.%s",
			reading, limit, cite, lapsed)
	}
}

func unitSuffix(unit string) string {
	if unit == "" {
		return ""
	}
	return " " + unit
}

// WorstVerdict picks the verdict a day takes from its readings.
func WorstVerdict(flags []Flag) Verdict {
	worst := VerdictWithin
	if len(flags) == 0 {
		return VerdictNoLimit
	}
	for _, f := range flags {
		if f.Verdict.Severity() > worst.Severity() {
			worst = f.Verdict
		}
	}
	return worst
}
