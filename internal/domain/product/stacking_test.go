package product

import (
	"errors"
	"testing"
	"time"
)

func TestNewStackingBounds(t *testing.T) {
	for _, tc := range []struct {
		orientation string
		load        int64
		ok          bool
	}{
		{"ANY", 0, true}, {"UPRIGHT", MaxLoadOnTopG, true},
		{"ANY", -1, false}, {"ANY", MaxLoadOnTopG + 1, false},
		{"", 0, false}, {"upright", 0, false}, {"SIDEWAYS", 0, false},
	} {
		s, err := NewStacking(tc.orientation, tc.load)
		if tc.ok != (err == nil) || (!tc.ok && !errors.Is(err, ErrInvalidStacking)) {
			t.Fatalf("NewStacking(%q, %d) err = %v", tc.orientation, tc.load, err)
		}
		if tc.ok && (string(s.Orientation()) != tc.orientation || s.MaxLoadOnTopG() != tc.load) {
			t.Fatalf("NewStacking(%q, %d) = %+v", tc.orientation, tc.load, s)
		}
	}
}

func stackedProduct(t *testing.T) *Product {
	t.Helper()
	def := func(level PackLevel, units int) PackLevelDef {
		g := gtinEach
		if level == PackLevelCase {
			g = gtinCase
		}
		return RehydratePackLevelDef(PackLevelSpec{Level: level, GTIN: g, UnitsPerPack: units}, nil, time.Unix(0, 0), nil)
	}
	h := RehydratePackagingHierarchy([]PackLevelDef{def(PackLevelEach, 1), def(PackLevelCase, 12)})
	return RehydrateWithPackaging("SKU-1", "Battery", nil, "", PhysicalProfile{}, h, 3)
}

func TestDeclareStacking(t *testing.T) {
	p := stackedProduct(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	s, _ := NewStacking("UPRIGHT", 0)

	if _, err := p.Stacking(PackLevelCase); !errors.Is(err, ErrStackingNotDeclared) {
		t.Fatalf("undeclared: %v", err)
	}
	events, err := p.DeclareStacking(PackLevelCase, s, now)
	if err != nil || len(events) != 1 {
		t.Fatalf("declare: %v %v", events, err)
	}
	ev := events[0].(ProductStackingDeclared)
	if ev.EventName() != "ProductStackingDeclared" || ev.Level != PackLevelCase || ev.Stacking != s || ev.Version != 4 || p.Version() != 4 || !ev.At.Equal(now) {
		t.Fatalf("event = %+v", ev)
	}
	if got, err := p.Stacking(PackLevelCase); err != nil || got != s {
		t.Fatalf("read back: %+v %v", got, err)
	}
}

// The level may be the first one of the hierarchy, at index 0.
func TestDeclareStackingOnTheFirstLevel(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	p := RehydrateWithPackaging("SKU-1", "d", nil, "", PhysicalProfile{},
		RehydratePackagingHierarchy([]PackLevelDef{stackedProduct(t).packaging.defs[1]}), 1)
	s, err := NewStacking("ANY", 7)
	if err != nil {
		t.Fatal(err)
	}
	if events, err := p.DeclareStacking(PackLevelCase, s, now); err != nil || len(events) != 1 {
		t.Fatalf("declare on the first level: %v %v", events, err)
	}
}

func TestRedeclaringStacking(t *testing.T) {
	p := stackedProduct(t)
	now := time.Now()
	s, _ := NewStacking("UPRIGHT", 0)
	if _, err := p.DeclareStacking(PackLevelCase, s, now); err != nil {
		t.Fatal(err)
	}
	if events, err := p.DeclareStacking(PackLevelCase, s, now); err != nil || len(events) != 0 || p.Version() != 4 {
		t.Fatalf("repeat: %v %v version %d", events, err, p.Version())
	}
	other, _ := NewStacking("UPRIGHT", 1)
	if events, err := p.DeclareStacking(PackLevelCase, other, now); err != nil || len(events) != 1 || p.Version() != 5 {
		t.Fatalf("replace: %v %v version %d", events, err, p.Version())
	}
}

func TestDeclareStackingRefusals(t *testing.T) {
	p := stackedProduct(t)
	s, _ := NewStacking("ANY", 5)
	for level, want := range map[PackLevel]error{
		PackLevelEach:   ErrStackingNotSupported,
		PackLevelPallet: ErrStackingNotSupported,
		"BOX":           ErrInvalidPackLevel,
		PackLevelInner:  ErrPackLevelNotFound,
	} {
		if _, err := p.DeclareStacking(level, s, time.Now()); !errors.Is(err, want) {
			t.Fatalf("declare %s: %v, want %v", level, err, want)
		}
		if _, err := p.Stacking(level); !errors.Is(err, want) {
			t.Fatalf("read %s: %v, want %v", level, err, want)
		}
	}
	if p.Version() != 3 {
		t.Fatalf("a refusal bumped the version to %d", p.Version())
	}
}

func TestRetiringALevelEndsItsStacking(t *testing.T) {
	p := stackedProduct(t)
	s, _ := NewStacking("ANY", 5)
	if _, err := p.DeclareStacking(PackLevelCase, s, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.RetirePackLevel(PackLevelCase, "gone", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Stacking(PackLevelCase); !errors.Is(err, ErrPackLevelNotFound) {
		t.Fatalf("retired level: %v", err)
	}
	def, _ := p.PackLevels().ByGTIN(gtinCase)
	if got, ok := def.Stacking(); !ok || got != s {
		t.Fatalf("history lost: %+v %v", got, ok)
	}
}
