package product

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// productModel mirrors the Product's description, declared dimensions, latest measurement
// time and version. The documented rules: an identical command is a no-op (no event, no
// version bump), a changed one raises exactly one event and bumps the version once, a
// refused one changes nothing, and a measurement older than the current one is stale.
type productModel struct {
	p            *Product
	version      int64
	desc         string
	dims         *UnitDimensions
	measuredAt   time.Time
	measuredDims UnitDimensions
}

func (m *productModel) expectOne(t *rapid.T, what string, events []Event, changed bool) {
	switch {
	case changed && len(events) != 1:
		t.Fatalf("%s changed the product but raised %d events", what, len(events))
	case !changed && len(events) != 0:
		t.Fatalf("%s changed nothing but raised %d events", what, len(events))
	}
	if changed {
		m.version++
	}
}

func (m *productModel) changeDescription(t *rapid.T) {
	d := rapid.StringN(0, MaxDescriptionLength+3, -1).Draw(t, "description")
	events, err := m.p.ChangeDescription(d, t0)
	if err != nil {
		if !errors.Is(err, ErrInvalidDescription) {
			t.Fatalf("ChangeDescription(%q): %v", d, err)
		}
		m.expectOne(t, "refused ChangeDescription", events, false)
		return
	}
	changed := d != m.desc
	m.expectOne(t, "ChangeDescription", events, changed)
	m.desc = d
}

func (m *productModel) declareDimensions(t *rapid.T) {
	l, w, h := rapid.Int64Range(1, 5).Draw(t, "l"), rapid.Int64Range(1, 5).Draw(t, "w"), rapid.Int64Range(1, 5).Draw(t, "h")
	d, err := NewUnitDimensions(l, w, h, rapid.Int64Range(1, 5).Draw(t, "g"))
	if err != nil {
		t.Fatalf("dimensions: %v", err)
	}
	changed := m.dims == nil || *m.dims != d
	m.expectOne(t, "DeclareDimensions", m.p.DeclareDimensions(d, t0), changed)
	m.dims = &d
}

func (m *productModel) recordMeasurement(t *rapid.T) {
	at := t0.Add(time.Duration(rapid.IntRange(-3, 3).Draw(t, "dayOffset")) * 24 * time.Hour)
	d, err := NewUnitDimensions(rapid.Int64Range(1, 3).Draw(t, "ml"), 1, 1, rapid.Int64Range(1, 3).Draw(t, "mg"))
	if err != nil {
		t.Fatalf("dimensions: %v", err)
	}
	meas, err := NewMeasurement(d, at, "", t0.Add(7*24*time.Hour))
	if err != nil {
		t.Fatalf("measurement: %v", err)
	}
	events, err := m.p.RecordMeasurement(meas, t0)
	stale := !m.measuredAt.IsZero() && at.Before(m.measuredAt)
	if stale {
		if !errors.Is(err, ErrStaleMeasurement) {
			t.Fatalf("older measurement: err=%v, want ErrStaleMeasurement", err)
		}
		m.expectOne(t, "stale RecordMeasurement", events, false)
		return
	}
	if err != nil {
		t.Fatalf("RecordMeasurement: %v", err)
	}
	changed := m.measuredAt.IsZero() || !m.measuredAt.Equal(at) || m.measuredDims != d
	m.expectOne(t, "RecordMeasurement", events, changed)
	m.measuredAt, m.measuredDims = at, d
}

func (m *productModel) check(t *rapid.T) {
	if m.p.Version() != m.version || m.p.Description() != m.desc {
		t.Fatalf("version=%d description=%q, model version=%d description=%q", m.p.Version(), m.p.Description(), m.version, m.desc)
	}
	if cur, ok := m.p.PhysicalProfile().Measured(); ok && !cur.MeasuredAt().Equal(m.measuredAt) {
		t.Fatalf("measured at %v, model %v", cur.MeasuredAt(), m.measuredAt)
	}
}

// TestProductChangesAreIdempotentAndVersionedProp: random description, dimension and
// measurement commands keep the Product equal to its model.
func TestProductChangesAreIdempotentAndVersionedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p, events, err := Register("SKU-1", "battery", t0)
		if err != nil || len(events) != 1 || p.Version() != 1 {
			t.Fatalf("register: %v %v v%d", err, events, p.Version())
		}
		m := &productModel{p: p, version: 1, desc: "battery"}
		t.Repeat(map[string]func(*rapid.T){
			"description": m.changeDescription, "dimensions": m.declareDimensions,
			"measurement": m.recordMeasurement, "": m.check,
		})
	})
}
