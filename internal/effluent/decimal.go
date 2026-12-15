package effluent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Decimal is an exact decimal number: units scaled by a power of ten.
//
// Every number in this register is a measurement an inspector will reconcile
// against a flow-meter totaliser or a laboratory sheet. A pH of 7.25 typed by
// the operator must still read 7.25 after a save, a reload and an export, and
// must compare against a consented limit of 7.25 as equal — which binary
// floating point does not guarantee for either. So the value is carried as an
// integer count of the smallest unit the parameter is measured in, and the
// scale travels with it.
//
// 7.25 is Decimal{units: 725, scale: 2}. The JSON form is the string "7.25",
// never a JSON number, because a JSON number round-trips through a float in
// most readers.
type Decimal struct {
	units int64
	scale uint8
}

// maxScale caps the decimal places any reading or limit may carry. Six is far
// past any instrument a dye house owns and keeps every comparison inside int64.
const maxScale = 6

// maxUnits keeps rescaling for a comparison from overflowing int64 even when
// one side is at maxScale.
const maxUnits = int64(1_000_000_000_000) // 1e12

// D builds a Decimal from an integer count of units at a scale, for tests and
// for literals inside this package.
func D(units int64, scale uint8) Decimal {
	if scale > maxScale {
		panic("effluent: scale beyond maxScale")
	}
	return Decimal{units: units, scale: scale}
}

// ParseDecimal reads a plain decimal number: an optional sign, digits, an
// optional fractional part. No exponents, no thousands separators, no spaces
// inside the number — a reading sheet has none of those and accepting them
// invites "1,250" to be read as 1.
func ParseDecimal(raw string) (Decimal, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return Decimal{}, fmt.Errorf("no number given")
	}
	negative := false
	switch text[0] {
	case '+':
		text = text[1:]
	case '-':
		negative = true
		text = text[1:]
	}
	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" && frac == "" {
		return Decimal{}, fmt.Errorf("%q is not a number", raw)
	}
	if hasFrac && frac == "" {
		return Decimal{}, fmt.Errorf("%q ends in a decimal point", raw)
	}
	if len(frac) > maxScale {
		return Decimal{}, fmt.Errorf("%q has more than %d decimal places", raw, maxScale)
	}
	digits := whole + frac
	if digits == "" || strings.TrimLeft(digits, "0123456789") != "" {
		return Decimal{}, fmt.Errorf("%q is not a number", raw)
	}
	units, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return Decimal{}, fmt.Errorf("%q is too large to record", raw)
	}
	if units > maxUnits {
		return Decimal{}, fmt.Errorf("%q is too large to record", raw)
	}
	if negative {
		units = -units
	}
	return Decimal{units: units, scale: uint8(len(frac))}, nil
}

// MustParseDecimal is for tests and literals in this repository.
func MustParseDecimal(raw string) Decimal {
	d, err := ParseDecimal(raw)
	if err != nil {
		panic(err)
	}
	return d
}

// String renders the number with exactly the decimal places it was given, so a
// totaliser read to three places does not come back looking like two.
func (d Decimal) String() string {
	sign := ""
	units := d.units
	if units < 0 {
		sign = "-"
		units = -units
	}
	digits := strconv.FormatInt(units, 10)
	if d.scale == 0 {
		return sign + digits
	}
	for len(digits) <= int(d.scale) {
		digits = "0" + digits
	}
	cut := len(digits) - int(d.scale)
	return sign + digits[:cut] + "." + digits[cut:]
}

// Scale is the number of decimal places the value carries.
func (d Decimal) Scale() uint8 { return d.scale }

// IsZero and Negative answer the two questions the validators ask.
func (d Decimal) IsZero() bool   { return d.units == 0 }
func (d Decimal) Negative() bool { return d.units < 0 }

// Cmp compares two decimals exactly, whatever scales they were typed at, so
// 7.2 and 7.20 are equal and 7.2 is below 7.25.
func (d Decimal) Cmp(o Decimal) int {
	left, right := d.units, o.units
	for s := d.scale; s < o.scale; s++ {
		left *= 10
	}
	for s := o.scale; s < d.scale; s++ {
		right *= 10
	}
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

// MarshalJSON writes the number as a string. A JSON number here would be read
// back through a float by most readers, which is the whole thing this type
// exists to avoid.
func (d Decimal) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts the string form, and also a bare JSON number so a file
// hand-edited by its owner still loads — it is parsed from the raw text, not
// through a float.
func (d *Decimal) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" {
		*d = Decimal{}
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		if strings.TrimSpace(s) == "" {
			*d = Decimal{}
			return nil
		}
		parsed, err := ParseDecimal(s)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	parsed, err := ParseDecimal(text)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
