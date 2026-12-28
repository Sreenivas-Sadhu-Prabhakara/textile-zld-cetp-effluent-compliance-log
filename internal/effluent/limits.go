package effluent

// This is the only file in the repository that holds a consented limit, a
// consent record or the name of a rule. Nothing numeric is shipped in it.
//
// WHY NOTHING NUMERIC IS SHIPPED
//
// The pH band, the TDS ceiling, the daily flow cap and the zero-liquid-
// discharge conditions a dye house works to are conditions of *that unit's own*
// Consent to Operate. They are set unit by unit by the State Pollution Control
// Board, they differ between Tirupur, Pali, Panipat and Surat, they differ
// between a CETP member and a standalone unit, and they are revised when the
// Board amends the consent. There is no national table to copy them from.
//
// A limit guessed on the generous side misses a real excursion — the failure
// that gets a unit sealed. A limit guessed on the strict side floods the
// register with excursions that are not excursions, and a register that cries
// wolf stops being read. So every limit in this tool is typed in by the
// operator from their own consent document, carries the reference of the
// document it came from, and is shipped UNVERIFIED until the operator confirms
// it against the paper. Until it is confirmed the tool gives NO excursion
// verdict against it at all.

import (
	"fmt"
	"strings"
	"time"
)

// The instruments this tool names. These are the rules the register exists to
// serve; the tool implements none of their numbers, because their numbers are
// in each unit's own consent and authorisation.
const (
	RuleWaterAct    = "Water (Prevention and Control of Pollution) Act, 1974"
	RuleConsent     = "Consent to Operate issued by the State Pollution Control Board under the Water (Prevention and Control of Pollution) Act, 1974"
	RuleZLD         = "Zero Liquid Discharge conditions, as imposed in the unit's own consent or by the CETP agreement"
	RuleHazWaste    = "Hazardous and Other Wastes (Management and Transboundary Movement) Rules, 2016 — authorisation held by the unit"
	ConsentCTO      = "cto"
	ConsentHazWaste = "hazwaste"
)

// CTOUntilCancelledFrom is the day a Consent to Operate began to stay valid
// until it is cancelled, with no renewal: the consent guidelines under the
// Water Act 1974, as amended by G.S.R. 63(E) of 23 January 2026, in force 27
// January 2026 —
// https://dste.py.gov.in/ppcc/pdf/Notification/Water%20Pollution%20(Grant,%20Refusal%2023.01.2026.pdf
// A printed end date that ran out before this day was a lapse under the rule
// then in force. One on or after it is not: the limits stay binding until the
// Board amends or cancels the consent. The notification has no transitional
// clause for such dates, so the tool says to confirm with the Board.
// A hazardous waste authorisation still has a term and still lapses.
var CTOUntilCancelledFrom = NewDate(2026, 1, 27)

// CTORuleSource is the citation printed beside every until-cancelled line.
const CTORuleSource = "consent guidelines as amended by G.S.R. 63(E) of 23 January 2026, in force 27 January 2026"

// Bound is which side of a limit a reading must stay on.
type Bound string

const (
	// Maximum: the reading must not go above the limit (a TDS ceiling, an
	// upper pH, a daily flow cap).
	Maximum Bound = "max"
	// Minimum: the reading must not go below the limit (a lower pH).
	Minimum Bound = "min"
)

// ParseBound resolves the wire value and refuses anything else.
func ParseBound(raw string) (Bound, error) {
	switch Bound(strings.ToLower(strings.TrimSpace(raw))) {
	case Maximum:
		return Maximum, nil
	case Minimum:
		return Minimum, nil
	}
	return "", fmt.Errorf("%q is not a bound — a limit is either a maximum or a minimum", raw)
}

// Label renders the bound for a sentence.
func (b Bound) Label() string {
	if b == Minimum {
		return "minimum"
	}
	return "maximum"
}

// Limit is one consented limit, as typed in by the operator from their own
// consent document.
type Limit struct {
	ID string `json:"id"`
	// Point is the monitoring point the limit applies at, or "" for every
	// point. A CETP inlet condition and an ETP outlet condition are different
	// conditions and routinely different numbers.
	Point    string   `json:"point"`
	Quantity Quantity `json:"quantity"`
	Bound    Bound    `json:"bound"`
	Value    Decimal  `json:"value"`
	// ConsentRef is the reference of the document the figure was read off —
	// the consent order number, as printed on it.
	ConsentRef string `json:"consentRef"`
	// Clause is the condition or schedule item within that document.
	Clause string `json:"clause"`
	// EffectiveFrom is the day the condition started to apply, where the
	// operator knows it. A zero date means "as far back as this register goes".
	EffectiveFrom Date `json:"effectiveFrom"`
	// Note is the operator's own wording of the condition.
	Note string `json:"note"`
	// Confirmed records that a person has read this figure back against the
	// consent document. Until then the tool returns no verdict against it.
	Confirmed   bool      `json:"confirmed"`
	ConfirmedBy string    `json:"confirmedBy"`
	ConfirmedAt time.Time `json:"confirmedAt"`
}

// Validate checks a limit is usable before it is stored. It never checks
// whether the figure is *right* — only the operator's consent document can say
// that, which is what confirmation is for.
func (l *Limit) Validate() error {
	l.ID = strings.TrimSpace(l.ID)
	l.Point = strings.TrimSpace(l.Point)
	l.ConsentRef = strings.TrimSpace(l.ConsentRef)
	l.Clause = strings.TrimSpace(l.Clause)
	l.Note = strings.TrimSpace(l.Note)
	if _, ok := l.Quantity.Describe(); !ok {
		return fmt.Errorf("%q is not a parameter this tool records", string(l.Quantity))
	}
	if l.Bound != Maximum && l.Bound != Minimum {
		return fmt.Errorf("a limit is either a maximum or a minimum")
	}
	// A limit is a reading too: a pH ceiling of 20 or a negative TDS cap is a
	// typing slip, and storing it would make every reading look compliant.
	if err := ValidateValue(l.Quantity, l.Value); err != nil {
		return fmt.Errorf("that limit is not a possible value: %w", err)
	}
	if l.ConsentRef == "" {
		return fmt.Errorf("every limit needs the reference of the consent document it was read off — that reference is printed on every excursion flag")
	}
	return nil
}

// Describe renders the limit as one phrase, used in flags and exports.
func (l Limit) Describe() string {
	out := l.Quantity.Label() + " " + l.Bound.Label() + " " + l.Quantity.WithUnit(l.Value)
	out += " (Consent to Operate " + l.ConsentRef
	if l.Clause != "" {
		out += ", " + l.Clause
	}
	return out + ")"
}

// AppliesAt reports whether the limit governs this point on this day.
func (l Limit) AppliesAt(point string, on Date) bool {
	if l.Point != "" && l.Point != point {
		return false
	}
	if !l.EffectiveFrom.Zero() && on.Before(l.EffectiveFrom) {
		return false
	}
	return true
}

// Consent is a consent or authorisation document the limits were read off.
//
// This tool keeps only what an excursion flag has to be able to cite and what
// tells the operator their limits have gone out of date. Applying for a consent
// to establish or to operate, and the periodic returns under the hazardous
// waste rules, are a different job and a different tool — see the cross-link in
// the README and the documentation site.
type Consent struct {
	Reference string `json:"reference"`
	// Kind is "cto" for a Consent to Operate or "hazwaste" for a hazardous
	// waste authorisation.
	Kind      string `json:"kind"`
	Authority string `json:"authority"`
	ValidFrom Date   `json:"validFrom"`
	ValidTo   Date   `json:"validTo"`
	// UntilCancelled is set for a Consent to Operate that prints no end date
	// because it stays valid until cancelled (see CTOUntilCancelledFrom).
	UntilCancelled bool   `json:"untilCancelled"`
	Note           string `json:"note"`
}

// Validate checks the consent record is usable.
func (c *Consent) Validate() error {
	c.Reference = strings.TrimSpace(c.Reference)
	c.Authority = strings.TrimSpace(c.Authority)
	c.Note = strings.TrimSpace(c.Note)
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	if c.Reference == "" {
		return fmt.Errorf("a consent record needs the reference printed on the document")
	}
	if c.Kind != ConsentCTO && c.Kind != ConsentHazWaste {
		return fmt.Errorf("a consent record is either a Consent to Operate or a hazardous waste authorisation")
	}
	if c.UntilCancelled && c.Kind != ConsentCTO {
		return fmt.Errorf("only a Consent to Operate is valid until cancelled; a hazardous waste authorisation has a term — enter its valid-to date")
	}
	if c.UntilCancelled && !c.ValidTo.Zero() {
		return fmt.Errorf("a consent valid until cancelled has no valid-to date; clear one or the other")
	}
	if !c.ValidFrom.Zero() && !c.ValidTo.Zero() && c.ValidTo.Before(c.ValidFrom) {
		return fmt.Errorf("the consent cannot run out (%s) before it starts (%s)", c.ValidTo, c.ValidFrom)
	}
	return nil
}

// KindLabel names the document.
func (c Consent) KindLabel() string {
	if c.Kind == ConsentHazWaste {
		return "Hazardous waste authorisation"
	}
	return "Consent to Operate"
}

// LapsedOn reports whether the document had run out on a given day. A record
// with no validity date recorded is never reported as lapsed — the tool does
// not invent a validity period, and says so where the date is missing. A
// Consent to Operate whose printed date was still running on 27 January 2026
// is never lapsed: see DatePassedOn.
func (c Consent) LapsedOn(on Date) bool {
	if c.ValidTo.Zero() || c.UnderUntilCancelledRule() {
		return false
	}
	return on.After(c.ValidTo)
}

// DatePassedOn reports a Consent to Operate whose printed end date, on or
// after 27 January 2026, had gone by on the given day. Its limits still apply
// until the Board amends or cancels it.
func (c Consent) DatePassedOn(on Date) bool {
	return c.UnderUntilCancelledRule() && on.After(c.ValidTo)
}

// UnderUntilCancelledRule is a Consent to Operate whose printed end date falls
// on or after 27 January 2026: that date is not an expiry to count down to.
func (c Consent) UnderUntilCancelledRule() bool {
	return c.Kind == ConsentCTO && !c.ValidTo.Zero() && !c.ValidTo.Before(CTOUntilCancelledFrom)
}
