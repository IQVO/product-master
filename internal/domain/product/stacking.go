package product

import (
	"errors"
	"fmt"
	"time"
)

// Stackability and orientation of a pack level (ADR 0019). Which goods may
// share a pallet is NOT declared here: consumers derive it from the
// classification.

// MaxLoadOnTopG bounds the weight a pack may carry. A plain literal (the
// mutation sensor reports constant arithmetic as uncovered).
const MaxLoadOnTopG = 100000000

var (
	// ErrInvalidStacking is returned for an orientation other than ANY or
	// UPRIGHT, or a load on top outside 0..MaxLoadOnTopG.
	ErrInvalidStacking = errors.New("invalid stacking declaration")
	// ErrStackingNotSupported is returned for stacking on a level other than
	// INNER or CASE.
	ErrStackingNotSupported = errors.New("stacking is declared for INNER and CASE levels only")
	// ErrStackingNotDeclared is returned when an active level has no stacking
	// declaration.
	ErrStackingNotDeclared = errors.New("no stacking is declared for this pack level")
)

// Orientation is how a pack may be placed.
type Orientation string

// The closed set of orientations.
const (
	// OrientationAny allows the pack on any face.
	OrientationAny Orientation = "ANY"
	// OrientationUpright keeps the pack's height vertical.
	OrientationUpright Orientation = "UPRIGHT"
)

// Stacking is the value object of one declaration. MaxLoadOnTopG 0 means
// nothing may be placed on top.
type Stacking struct {
	orientation   Orientation
	maxLoadOnTopG int64
}

// NewStacking validates an orientation and a load on top in grams.
func NewStacking(orientation string, maxLoadOnTopG int64) (Stacking, error) {
	o := Orientation(orientation)
	if o != OrientationAny && o != OrientationUpright {
		return Stacking{}, fmt.Errorf("%w: orientation must be ANY or UPRIGHT", ErrInvalidStacking)
	}
	if maxLoadOnTopG < 0 || maxLoadOnTopG > MaxLoadOnTopG {
		return Stacking{}, fmt.Errorf("%w: maxLoadOnTopG must be 0..%d", ErrInvalidStacking, MaxLoadOnTopG)
	}
	return Stacking{orientation: o, maxLoadOnTopG: maxLoadOnTopG}, nil
}

// RehydrateStacking rebuilds a persisted declaration without validation.
func RehydrateStacking(orientation Orientation, maxLoadOnTopG int64) Stacking {
	return Stacking{orientation: orientation, maxLoadOnTopG: maxLoadOnTopG}
}

// Orientation returns the allowed orientation.
func (s Stacking) Orientation() Orientation { return s.orientation }

// MaxLoadOnTopG returns the weight the pack may carry, in grams.
func (s Stacking) MaxLoadOnTopG() int64 { return s.maxLoadOnTopG }

// Stacking returns the definition's declaration, if any.
func (d PackLevelDef) Stacking() (Stacking, bool) {
	if d.stacking == nil {
		return Stacking{}, false
	}
	return *d.stacking, true
}

// WithStacking returns d carrying s (used to rehydrate a persisted level).
func (d PackLevelDef) WithStacking(s Stacking) PackLevelDef {
	d.stacking = &s
	return d
}

// checkStackingLevel accepts the levels stacking is declared for.
func checkStackingLevel(level PackLevel) error {
	switch level {
	case PackLevelInner, PackLevelCase:
		return nil
	case PackLevelEach, PackLevelPallet:
		return fmt.Errorf("%w: not %s", ErrStackingNotSupported, level)
	default:
		return fmt.Errorf("%w: %q", ErrInvalidPackLevel, string(level))
	}
}

// Stacking returns the declaration in effect at level: the one of the active
// definition. A retired level has none in effect.
func (p *Product) Stacking(level PackLevel) (Stacking, error) {
	if err := checkStackingLevel(level); err != nil {
		return Stacking{}, err
	}
	def, ok := p.packaging.Active(level)
	if !ok {
		return Stacking{}, fmt.Errorf("%w: no active %s level", ErrPackLevelNotFound, level)
	}
	s, declared := def.Stacking()
	if !declared {
		return Stacking{}, fmt.Errorf("%w: %s", ErrStackingNotDeclared, level)
	}
	return s, nil
}

// DeclareStacking sets or replaces the declaration of the active INNER or
// CASE level (ADR 0019). The identical declaration is no change. The
// declaration belongs to the pack level definition: retiring the level, or
// superseding its GTIN, ends it.
func (p *Product) DeclareStacking(level PackLevel, s Stacking, now time.Time) ([]Event, error) {
	if err := checkStackingLevel(level); err != nil {
		return nil, err
	}
	i := p.packaging.indexActive(level)
	if i < 0 {
		return nil, fmt.Errorf("%w: no active %s level", ErrPackLevelNotFound, level)
	}
	if current, ok := p.packaging.defs[i].Stacking(); ok && current == s {
		return nil, nil
	}
	p.packaging.defs[i] = p.packaging.defs[i].WithStacking(s)
	p.bump()
	return []Event{ProductStackingDeclared{Header: p.header(now), Level: level, Stacking: s}}, nil
}
