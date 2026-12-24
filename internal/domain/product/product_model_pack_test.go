package product

import (
	"slices"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/product-master/internal/domain/shared/gs1"
)

// The pack-level half of the Product model test (product_model_prop_test.go): the generator and
// the prediction of DeclarePackLevel (ADR 0011).

// predictDeclare predicts DeclarePackLevel(s, now) on m (a clone; the caller keeps it only on
// success) in the documented rule order: the shape of the spec, then a GTIN the product already
// holds (re-declaration), then a new GTIN (child level, units per pack, contents, supersede).
func (m *pmModel) predictDeclare(s PackLevelSpec, now time.Time) (string, []Event, error) {
	if label, err := pmPredictShape(s); err != nil {
		return label, nil, err
	}
	if l := m.byGTIN(s.GTIN); l != nil {
		return m.predictRedeclare(l, s, now)
	}
	return m.predictNew(s, now)
}

func pmPredictShape(s PackLevelSpec) (string, error) {
	each := s.Level == PackLevelEach
	switch {
	case pmRank[s.Level] == 0:
		return "declare:invalid-level", ErrInvalidPackLevel
	case s.GTIN.IsZero():
		return "declare:invalid-gtin", ErrInvalidGTIN
	case s.GTIN == gtinVar:
		return "declare:variable-measure", ErrVariableMeasureUnsupported
	case s.UnitsPerPack < 0 || s.UnitsPerPack > MaxPackQuantity:
		return "declare:quantity", ErrInvalidPackQuantity
	case each && (s.QtyOfChild != 0 || !s.ChildGTIN.IsZero() || s.UnitsPerPack > 1):
		return "declare:quantity", ErrInvalidPackQuantity
	case each:
		return "", nil
	case s.QtyOfChild < 2 || s.QtyOfChild > MaxPackQuantity:
		return "declare:quantity", ErrInvalidPackQuantity
	case s.ChildGTIN.IsZero():
		return "declare:order", ErrPackLevelOrder
	}
	return "", nil
}

func pmSameDims(a, b *UnitDimensions) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// predictRedeclare: a held GTIN is only re-declarable at its own active level with the same
// content quantity; then flags and declared dimensions change in place.
func (m *pmModel) predictRedeclare(l *pmLevel, s PackLevelSpec, now time.Time) (string, []Event, error) {
	switch {
	case l.level != s.Level || l.to != nil:
		return "declare:assigned", nil, ErrGtinAlreadyAssigned
	case l.child != s.ChildGTIN || l.qty != s.QtyOfChild || (s.UnitsPerPack != 0 && s.UnitsPerPack != l.units):
		return "declare:immutable", nil, ErrPackQuantityImmutable
	case l.orderable == s.IsOrderable && l.despatch == s.IsDespatchUnit && pmSameDims(l.dims, s.Dims):
		return "declare:noop", nil, nil
	case s.Dims != nil && m.belowContents(l.child, l.qty, s.Dims.weightG):
		return "declare:below-contents", nil, ErrPackDimensionsBelowContents
	}
	l.dims, l.orderable, l.despatch = pmDims(s.Dims), s.IsOrderable, s.IsDespatchUnit
	m.version++
	return "declare:change", []Event{ProductPackLevelDeclared{Header: m.header(now), Def: l.def()}}, nil
}

// predictNew: a new GTIN needs an active child level below it on this product; its units per pack
// is qty x the child's; a new GTIN at an active level supersedes (end-dates) the old one first.
func (m *pmModel) predictNew(s PackLevelSpec, now time.Time) (string, []Event, error) {
	units := 1
	if s.Level != PackLevelEach {
		c := m.byGTIN(s.ChildGTIN)
		if c == nil || c.to != nil || pmRank[c.level] >= pmRank[s.Level] {
			return "declare:order", nil, ErrPackLevelOrder
		}
		units = s.QtyOfChild * c.units
		if units > MaxPackQuantity || (s.UnitsPerPack != 0 && s.UnitsPerPack != units) {
			return "declare:quantity", nil, ErrInvalidPackQuantity
		}
		if s.Dims != nil && m.belowContents(s.ChildGTIN, s.QtyOfChild, s.Dims.weightG) {
			return "declare:below-contents", nil, ErrPackDimensionsBelowContents
		}
	}
	label, events := "declare:new", []Event(nil)
	if old := m.active(s.Level); old != nil {
		label, events = "declare:supersede", append(events, m.endDate(old, "superseded", now))
	}
	l := &pmLevel{
		level: s.Level, gtin: s.GTIN, child: s.ChildGTIN, qty: s.QtyOfChild, units: units, dims: pmDims(s.Dims),
		orderable: s.IsOrderable, despatch: s.IsDespatchUnit, from: pmNorm(now),
	}
	m.levels = append(m.levels, l)
	m.version++
	return label, append(events, ProductPackLevelDeclared{Header: m.header(now), Def: l.def()}), nil
}

// declare runs DeclarePackLevel(s) against the prediction. Afterwards it overwrites the caller's
// dimensions: the product must have kept its own copy.
func (h *pmHarness) declare(t *rapid.T, s PackLevelSpec) {
	now := h.now(t)
	next := h.m.clone()
	label, want, wantErr := next.predictDeclare(s, now)
	events, err := h.p.DeclarePackLevel(s, now)
	if s.Dims != nil {
		*s.Dims = mustDims(7, 7, 7, 7)
	}
	h.expect(t, label, events, err, wantErr, want, next)
}

func (h *pmHarness) declareDrawn(t *rapid.T) {
	var s PackLevelSpec
	if len(h.m.levels) > 0 && rapid.IntRange(0, 2).Draw(t, "again") == 0 {
		s = h.againSpec(t)
	} else {
		s = h.newSpec(t, rapid.SampledFrom(pmLevels).Draw(t, "level"))
	}
	if rapid.IntRange(0, 2).Draw(t, "faulty") == 0 {
		h.fault(t, &s)
	}
	h.declare(t, s)
}

// freshGTIN prefers a pool GTIN the product has never held.
func (h *pmHarness) freshGTIN(t *rapid.T) gs1.GTIN {
	var unheld []gs1.GTIN
	for _, g := range pmPool {
		if h.m.byGTIN(g) == nil {
			unheld = append(unheld, g)
		}
	}
	if len(unheld) > 0 && rapid.IntRange(0, 3).Draw(t, "freshGTIN") > 0 {
		return rapid.SampledFrom(unheld).Draw(t, "unheld")
	}
	return rapid.SampledFrom(pmPool).Draw(t, "anyGTIN")
}

// newSpec is the next valid declaration at level: a fresh GTIN over an active child level below it.
func (h *pmHarness) newSpec(t *rapid.T, level PackLevel) PackLevelSpec {
	s := PackLevelSpec{Level: level, GTIN: h.freshGTIN(t), IsOrderable: rapid.Bool().Draw(t, "orderable"), IsDespatchUnit: rapid.Bool().Draw(t, "despatch")}
	if level == PackLevelEach {
		s.UnitsPerPack = rapid.SampledFrom([]int{0, 1}).Draw(t, "eachUnits")
		if rapid.Bool().Draw(t, "eachDims") {
			d := pmDrawDims(t, "each", pmWeights)
			s.Dims = &d
		}
		return s
	}
	var below []*pmLevel
	for _, l := range h.m.levels {
		if l.to == nil && pmRank[l.level] < pmRank[level] {
			below = append(below, l)
		}
	}
	if len(below) == 0 {
		s.ChildGTIN, s.QtyOfChild = rapid.SampledFrom(pmPool).Draw(t, "orphanChild"), 2
		return s
	}
	c := rapid.SampledFrom(below).Draw(t, "child")
	s.ChildGTIN, s.QtyOfChild = c.gtin, rapid.SampledFrom([]int{2, 3, 12}).Draw(t, "qty")
	if rapid.Bool().Draw(t, "explicitUnits") {
		s.UnitsPerPack = s.QtyOfChild * c.units
	}
	if rapid.Bool().Draw(t, "packDims") {
		d := pmDrawDims(t, "pack", pmBoundaryWeights(h.m, c.gtin, s.QtyOfChild))
		s.Dims = &d
	}
	return s
}

// againSpec declares a level the product holds again: same identity and quantities, flags and
// dimensions drawn (no change in 3 of 8 draws, a change, a different quantity, or a refusal when
// that level is retired).
func (h *pmHarness) againSpec(t *rapid.T) PackLevelSpec {
	pool := h.m.levels
	var active []*pmLevel
	for _, l := range h.m.levels {
		if l.to == nil {
			active = append(active, l)
		}
	}
	if len(active) > 0 && rapid.IntRange(0, 3).Draw(t, "againActive") > 0 {
		pool = active
	}
	l := rapid.SampledFrom(pool).Draw(t, "againLevel")
	s := PackLevelSpec{Level: l.level, GTIN: l.gtin, ChildGTIN: l.child, QtyOfChild: l.qty, IsOrderable: l.orderable, IsDespatchUnit: l.despatch, Dims: pmDims(l.dims)}
	if rapid.Bool().Draw(t, "againUnits") {
		s.UnitsPerPack = l.units
	}
	switch rapid.IntRange(0, 7).Draw(t, "againChange") {
	case 4:
		s.QtyOfChild++
	case 5:
		s.UnitsPerPack = l.units + 1
	case 1:
		s.IsOrderable = !s.IsOrderable
	case 2:
		s.IsDespatchUnit = !s.IsDespatchUnit
	case 3:
		d := pmDrawDims(t, "againDims", pmBoundaryWeights(h.m, l.child, l.qty))
		s.Dims = &d
	}
	return s
}

// fault injects exactly one defect into an otherwise valid spec.
func (h *pmHarness) fault(t *rapid.T, s *PackLevelSpec) {
	switch rapid.IntRange(0, 9).Draw(t, "fault") {
	case 0:
		s.Level = "BOX"
	case 1:
		s.GTIN = gs1.GTIN{}
	case 2:
		s.GTIN = gtinVar
	case 3:
		s.UnitsPerPack = rapid.SampledFrom([]int{-1, MaxPackQuantity + 1}).Draw(t, "badUnits")
	case 4:
		s.QtyOfChild = rapid.SampledFrom([]int{0, 1, MaxPackQuantity + 1}).Draw(t, "badQty")
	case 5:
		s.ChildGTIN = gs1.GTIN{}
		if s.Level == PackLevelEach {
			s.ChildGTIN = gtinEach
		}
	case 6:
		s.ChildGTIN = rapid.SampledFrom(append(slices.Clone(pmPool), s.GTIN)).Draw(t, "otherChild")
	case 7:
		s.UnitsPerPack = s.QtyOfChild*max(1, s.UnitsPerPack) + 1
	case 8:
		s.QtyOfChild = MaxPackQuantity
	default:
		s.QtyOfChild++
	}
}

// advance runs the real next legal declaration: EACH first, then a level above the highest
// active one; once a PALLET is active it supersedes, retires or measures a level.
func (h *pmHarness) advance(t *rapid.T) {
	if h.m.active(PackLevelEach) == nil {
		h.declare(t, h.newSpec(t, PackLevelEach))
		return
	}
	top := h.m.active(PackLevelEach)
	for _, l := range pmLevels {
		if a := h.m.active(l); a != nil {
			top = a
		}
	}
	if top.level != PackLevelPallet {
		var above []PackLevel
		for _, l := range pmLevels {
			if pmRank[l] > pmRank[top.level] {
				above = append(above, l)
			}
		}
		level := rapid.SampledFrom(above).Draw(t, "aboveLevel")
		h.declare(t, PackLevelSpec{Level: level, GTIN: h.freshGTIN(t), ChildGTIN: top.gtin, QtyOfChild: rapid.SampledFrom([]int{2, 3}).Draw(t, "advanceQty")})
		return
	}
	switch rapid.IntRange(0, 2).Draw(t, "palletStep") {
	case 0:
		h.retireAt(t, rapid.SampledFrom(pmLevels).Draw(t, "advanceRetire"), "discontinued")
	case 1:
		h.declare(t, h.newSpec(t, rapid.SampledFrom(pmLevels).Draw(t, "supersedeLevel")))
	default:
		h.measurePack(t)
	}
}
