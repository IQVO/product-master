package product

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func days(n int) *int { return &n }

func mustShelfLife(t *testing.T, basis string, total *int, atReceipt, atShip int) ShelfLife {
	t.Helper()
	s, err := NewShelfLife(basis, total, atReceipt, atShip)
	if err != nil {
		t.Fatalf("NewShelfLife(%s, %v, %d, %d): %v", basis, total, atReceipt, atShip, err)
	}
	return s
}

func TestNewShelfLifeBounds(t *testing.T) {
	for name, tc := range map[string]struct {
		basis             string
		total             *int
		atReceipt, atShip int
		ok                bool
	}{
		"only a basis":                       {"EXPIRY", nil, 0, 0, true},
		"best before":                        {"BEST_BEFORE", days(365), 180, 30, true},
		"smallest total":                     {"EXPIRY", days(1), 0, 0, true},
		"largest of everything":              {"EXPIRY", days(MaxShelfLifeDays), MaxShelfLifeDays, MaxShelfLifeDays, true},
		"minimums without a total":           {"EXPIRY", nil, MaxShelfLifeDays, 1, true},
		"all three equal":                    {"EXPIRY", days(10), 10, 10, true},
		"not date-controlled":                {"NONE", nil, 0, 0, true},
		"no basis":                           {"", nil, 0, 0, false},
		"lower case basis":                   {"expiry", nil, 0, 0, false},
		"unknown basis":                      {"HARVEST", nil, 0, 0, false},
		"total of zero":                      {"EXPIRY", days(0), 0, 0, false},
		"total too large":                    {"EXPIRY", days(MaxShelfLifeDays + 1), 0, 0, false},
		"negative minimum at receipt":        {"EXPIRY", nil, -1, -1, false},
		"negative minimum at ship":           {"EXPIRY", nil, 0, -1, false},
		"minimum at receipt too large":       {"EXPIRY", nil, MaxShelfLifeDays + 1, 0, false},
		"minimum at ship above receipt":      {"EXPIRY", nil, 9, 10, false},
		"minimum at receipt above the total": {"EXPIRY", days(9), 10, 0, false},
		"NONE with a total":                  {"NONE", days(1), 0, 0, false},
		"NONE with a minimum at receipt":     {"NONE", nil, 1, 0, false},
		"NONE with a minimum at ship":        {"NONE", nil, 0, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := NewShelfLife(tc.basis, tc.total, tc.atReceipt, tc.atShip)
			if !tc.ok {
				if !errors.Is(err, ErrInvalidShelfLife) || s != (ShelfLife{}) {
					t.Fatalf("got %+v, %v; want ErrInvalidShelfLife", s, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkShelfLifeGetters(t, s, tc.basis, tc.total, tc.atReceipt, tc.atShip)
		})
	}
}

type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func checkShelfLifeGetters(t fataler, s ShelfLife, basis string, total *int, atReceipt, atShip int) {
	t.Helper()
	got, given := s.TotalDays()
	if string(s.DateBasis()) != basis || s.MinDaysAtReceipt() != atReceipt || s.MinDaysAtShip() != atShip {
		t.Fatalf("shelf life = %+v, want %s %d %d", s, basis, atReceipt, atShip)
	}
	if given != (total != nil) || (total != nil && got != *total) || (total == nil && got != 0) {
		t.Fatalf("total = %d %v, want %v", got, given, total)
	}
}

// shelfLifeOracle states the invariants of ADR 0020 as one predicate.
func shelfLifeOracle(basis string, total *int, atReceipt, atShip int) bool {
	if basis == "NONE" {
		return total == nil && atReceipt == 0 && atShip == 0
	}
	if total != nil && (*total < 1 || *total > MaxShelfLifeDays || atReceipt > *total) {
		return false
	}
	return basis != "OTHER" && 0 <= atShip && atShip <= atReceipt && atReceipt <= MaxShelfLifeDays
}

// Whatever is accepted obeys every invariant, whatever is refused breaks at
// least one, and an accepted rule survives the repository path.
func TestShelfLifeInvariantsProp(t *testing.T) {
	near := rapid.SampledFrom([]int{-1, 0, 1, 2, 30, 31, MaxShelfLifeDays - 1, MaxShelfLifeDays, MaxShelfLifeDays + 1})
	n := rapid.OneOf(near, rapid.IntRange(-5, MaxShelfLifeDays+5))
	accepted, refused := 0, 0
	rapid.Check(t, func(t *rapid.T) {
		basis := rapid.SampledFrom([]string{"EXPIRY", "BEST_BEFORE", "NONE", "OTHER"}).Draw(t, "basis")
		var total *int
		if rapid.Bool().Draw(t, "hasTotal") {
			total = days(n.Draw(t, "total"))
		}
		atReceipt, atShip := n.Draw(t, "atReceipt"), n.Draw(t, "atShip")
		if rapid.Bool().Draw(t, "ordered") && atShip > atReceipt {
			atReceipt, atShip = atShip, atReceipt
		}
		valid := shelfLifeOracle(basis, total, atReceipt, atShip)
		s, err := NewShelfLife(basis, total, atReceipt, atShip)
		if valid != (err == nil) || (!valid && !errors.Is(err, ErrInvalidShelfLife)) {
			t.Fatalf("NewShelfLife(%s, %v, %d, %d) err = %v, want valid = %v", basis, total, atReceipt, atShip, err, valid)
		}
		if !valid {
			refused++
			return
		}
		accepted++
		checkShelfLifeGetters(t, s, basis, total, atReceipt, atShip)
		if again := RehydrateShelfLife(s.DateBasis(), total, s.MinDaysAtReceipt(), s.MinDaysAtShip()); again != s {
			t.Fatalf("rehydrated %+v differs from %+v", again, s)
		}
	})
	if accepted == 0 || refused == 0 {
		t.Fatalf("the generator reached %d accepted and %d refused rules", accepted, refused)
	}
}

func TestDeclareShelfLife(t *testing.T) {
	p := Rehydrate("SKU-1", "Milk", nil, "", PhysicalProfile{}, 3)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.FixedZone("BRT", -3*60*60))
	rule := mustShelfLife(t, "EXPIRY", days(30), 20, 5)

	if _, err := p.ShelfLife(); !errors.Is(err, ErrShelfLifeNotDeclared) {
		t.Fatalf("undeclared: %v", err)
	}
	events := p.DeclareShelfLife(rule, now)
	want := ProductShelfLifeDeclared{Header: Header{SKU: "SKU-1", Version: 4, At: now.UTC()}, ShelfLife: rule}
	if len(events) != 1 || events[0] != Event(want) || events[0].EventName() != "ProductShelfLifeDeclared" || p.Version() != 4 {
		t.Fatalf("events = %+v version %d, want %+v", events, p.Version(), want)
	}
	if got, err := p.ShelfLife(); err != nil || got != rule {
		t.Fatalf("read back: %+v %v", got, err)
	}
}

func TestRedeclaringShelfLife(t *testing.T) {
	p := Rehydrate("SKU-1", "Milk", nil, "", PhysicalProfile{}, 1)
	version := int64(1)
	// NONE is a declaration of its own: the first one is a change, and so is
	// moving to and from it. Every field counts
	// on its own.
	for _, rule := range []ShelfLife{
		mustShelfLife(t, "NONE", nil, 0, 0),
		mustShelfLife(t, "EXPIRY", nil, 0, 0),
		mustShelfLife(t, "BEST_BEFORE", nil, 0, 0),
		mustShelfLife(t, "BEST_BEFORE", days(30), 0, 0),
		mustShelfLife(t, "BEST_BEFORE", days(30), 20, 0),
		mustShelfLife(t, "BEST_BEFORE", days(30), 20, 5),
		mustShelfLife(t, "NONE", nil, 0, 0),
	} {
		version++
		if events := p.DeclareShelfLife(rule, time.Now()); len(events) != 1 || p.Version() != version {
			t.Fatalf("declare %+v: %v version %d, want one event at %d", rule, events, p.Version(), version)
		}
		if events := p.DeclareShelfLife(rule, time.Now()); len(events) != 0 || p.Version() != version {
			t.Fatalf("repeat %+v: %v version %d", rule, events, p.Version())
		}
	}
}

func TestWithShelfLifeLeavesTheOriginalAlone(t *testing.T) {
	p := Rehydrate("SKU-1", "Milk", nil, "", PhysicalProfile{}, 2)
	rule := mustShelfLife(t, "NONE", nil, 0, 0)
	stored := p.WithShelfLife(rule)
	if got, err := stored.ShelfLife(); err != nil || got != rule || stored.Version() != 2 || stored.SKU() != "SKU-1" {
		t.Fatalf("stored = %+v %v version %d", got, err, stored.Version())
	}
	if _, err := p.ShelfLife(); !errors.Is(err, ErrShelfLifeNotDeclared) {
		t.Fatalf("the original changed: %v", err)
	}
}
