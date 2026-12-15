package effluent

import (
	"fmt"
	"strings"
)

// Quantity is one measured parameter of a daily effluent reading.
//
// The set is deliberately small and fixed: these are the readings a dye house
// takes every day at its own meters and probes, and each one has a unit that is
// part of the number. A pH of 9 and a TDS of 9 are not comparable quantities,
// so the unit is carried in the data model and printed in the interface and on
// every export, never left to be inferred from a column heading.
type Quantity string

const (
	// PH is the hydrogen-ion activity of the effluent, unitless on the
	// conventional 0 to 14 scale.
	PH Quantity = "ph"
	// Flow is the volume discharged or treated over the day, in cubic metres.
	Flow Quantity = "flow"
	// TDS is total dissolved solids in milligrams per litre.
	TDS Quantity = "tds"
)

// Parameter describes one quantity: what it is called, what it is measured in
// and what values are physically possible for it.
type Parameter struct {
	Quantity Quantity `json:"quantity"`
	Label    string   `json:"label"`
	Unit     string   `json:"unit"`
	// Places is how many decimal places the interface offers by default. It is
	// a convenience for the form, not a limit: a value typed with fewer or more
	// places is stored exactly as typed, up to six.
	Places int `json:"places"`
	// Note explains the quantity in the operator's terms.
	Note string `json:"note"`
}

var parameters = []Parameter{
	{
		Quantity: PH,
		Label:    "pH",
		Unit:     "",
		Places:   2,
		Note:     "Unitless, on the conventional 0 to 14 scale. A value outside that range is refused rather than stored — it is an instrument fault or a typing slip, not a reading.",
	},
	{
		Quantity: Flow,
		Label:    "Flow",
		Unit:     "m³",
		Places:   3,
		Note:     "Volume for the day in cubic metres, as read off the flow meter or worked out from the totaliser. Negative flow is refused.",
	},
	{
		Quantity: TDS,
		Label:    "TDS",
		Unit:     "mg/L",
		Places:   2,
		Note:     "Total dissolved solids in milligrams per litre, from your own or the CETP's laboratory sheet. Negative TDS is refused.",
	},
}

// Parameters lists every quantity the tool records, for the interface to build
// its form and its column headings from.
func Parameters() []Parameter {
	out := make([]Parameter, len(parameters))
	copy(out, parameters)
	return out
}

// ParseQuantity resolves the wire value, refusing anything else. A select
// element that lost its value attribute submits its own label text, so an
// unknown quantity is rejected here on the server rather than stored as a
// parameter nothing will ever match a limit to.
func ParseQuantity(raw string) (Quantity, error) {
	key := Quantity(strings.ToLower(strings.TrimSpace(raw)))
	for _, p := range parameters {
		if p.Quantity == key {
			return key, nil
		}
	}
	return "", fmt.Errorf("%q is not a parameter this tool records (pH, flow or TDS)", raw)
}

// Describe returns the parameter record, and whether the quantity is known.
func (q Quantity) Describe() (Parameter, bool) {
	for _, p := range parameters {
		if p.Quantity == q {
			return p, true
		}
	}
	return Parameter{}, false
}

// Label is the parameter's display name, or the raw value for an unknown one so
// a stale data file still shows what it holds instead of an empty cell.
func (q Quantity) Label() string {
	if p, ok := q.Describe(); ok {
		return p.Label
	}
	return string(q)
}

// Unit is the unit of measurement, empty for pH which has none.
func (q Quantity) Unit() string {
	if p, ok := q.Describe(); ok {
		return p.Unit
	}
	return ""
}

// WithUnit renders a value with its unit the way it is shown and exported:
// "412.500 m³", "9.40" for pH.
func (q Quantity) WithUnit(value Decimal) string {
	unit := q.Unit()
	if unit == "" {
		return value.String()
	}
	return value.String() + " " + unit
}

// phFloor and phCeiling bound the conventional pH scale. They are not consented
// limits and are not editable: they are the range the measurement itself is
// defined on, and a reading outside them cannot be stored.
var (
	phFloor   = D(0, 0)
	phCeiling = D(14, 0)
)

// ValidateValue refuses a value that cannot physically be a reading of this
// quantity. It is deliberately not a compliance check: being inside these
// bounds says nothing at all about a consent condition. It only stops the
// register holding a number that is certainly wrong, because a stored wrong
// number is a number an inspector will be shown.
func ValidateValue(q Quantity, value Decimal) error {
	if _, ok := q.Describe(); !ok {
		return fmt.Errorf("%q is not a parameter this tool records", string(q))
	}
	switch q {
	case PH:
		if value.Cmp(phFloor) < 0 || value.Cmp(phCeiling) > 0 {
			return fmt.Errorf("pH %s is outside the 0 to 14 scale, so it cannot be a reading — check the probe and the sheet", value.String())
		}
	case Flow, TDS:
		if value.Negative() {
			p, _ := q.Describe()
			return fmt.Errorf("%s cannot be negative (%s %s given)", p.Label, value.String(), p.Unit)
		}
	}
	return nil
}
