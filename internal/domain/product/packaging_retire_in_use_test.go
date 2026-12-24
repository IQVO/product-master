package product

import (
	"errors"
	"strings"
	"testing"
)

// ADR 0017: RetirePackLevel refuses a level that an ACTIVE level names as its child
// (ErrPackLevelInUse); it never cascades and changes nothing on a refusal.

func TestRetireAReferencedLevelIsRefused(t *testing.T) {
	p := withCase(t)
	events, err := p.RetirePackLevel(PackLevelEach, "discontinued", t1)
	if !errors.Is(err, ErrPackLevelInUse) || events != nil {
		t.Fatalf("events=%v err=%v, want ErrPackLevelInUse and no event", events, err)
	}
	want := "pack level is the child of an active level: EACH " + gtinEach.String() +
		" is the child of the active CASE " + gtinCase.String() + "; retire CASE first"
	if err.Error() != want {
		t.Fatalf("message = %q\nwant      %q", err.Error(), want)
	}
	if p.Version() != 3 {
		t.Fatalf("version = %d, want 3: a refusal changes nothing", p.Version())
	}
	for _, l := range []PackLevel{PackLevelEach, PackLevelCase} {
		if _, ok := p.PackLevels().Active(l); !ok {
			t.Fatalf("%s is no longer active: a refusal must not touch any level", l)
		}
	}
}

func TestRetireTopDownSucceeds(t *testing.T) {
	p := withCase(t)
	if _, err := p.RetirePackLevel(PackLevelCase, "discontinued", t1); err != nil {
		t.Fatalf("retire CASE: %v", err)
	}
	events, err := p.RetirePackLevel(PackLevelEach, "discontinued", t1)
	if err != nil {
		t.Fatalf("retire EACH after its parent: %v", err)
	}
	if ev := onlyEvent(t, events).(ProductPackLevelRetired); ev.Level != PackLevelEach || ev.GTIN != gtinEach || p.Version() != 5 {
		t.Fatalf("event = %+v version %d", ev, p.Version())
	}
}

func TestRetireNamesEveryActiveParentLowestFirst(t *testing.T) {
	p := withEach(t)
	for _, s := range []PackLevelSpec{
		{Level: PackLevelPallet, GTIN: gtinPlt, ChildGTIN: gtinEach, QtyOfChild: 600},
		{Level: PackLevelInner, GTIN: gtinInner, ChildGTIN: gtinEach, QtyOfChild: 6},
	} {
		if _, err := p.DeclarePackLevel(s, t0); err != nil {
			t.Fatalf("declare %s: %v", s.Level, err)
		}
	}
	_, err := p.RetirePackLevel(PackLevelEach, "x", t1)
	if !errors.Is(err, ErrPackLevelInUse) || !strings.HasSuffix(err.Error(),
		"the active INNER "+gtinInner.String()+", PALLET "+gtinPlt.String()+"; retire INNER, PALLET first") {
		t.Fatalf("err = %v", err)
	}
	// An unreferenced level next to them (the INNER has no parent) retires normally.
	if _, err := p.RetirePackLevel(PackLevelInner, "x", t1); err != nil {
		t.Fatalf("retire the unreferenced INNER: %v", err)
	}
	if _, err := p.RetirePackLevel(PackLevelEach, "x", t1); !errors.Is(err, ErrPackLevelInUse) || !strings.HasSuffix(err.Error(), "retire PALLET first") {
		t.Fatalf("the retired INNER must no longer count: %v", err)
	}
}

func TestRetireIgnoresAParentOfAnotherGTIN(t *testing.T) {
	// A new EACH GTIN supersedes the old EACH; the active CASE still names the OLD (retired)
	// EACH, so the new EACH is referenced by nothing and retires.
	p := withCase(t)
	if _, err := p.DeclarePackLevel(PackLevelSpec{Level: PackLevelEach, GTIN: gtinOther, IsOrderable: true}, t1); err != nil {
		t.Fatalf("supersede EACH: %v", err)
	}
	if _, err := p.RetirePackLevel(PackLevelEach, "x", t2); err != nil {
		t.Fatalf("retire the unreferenced new EACH: %v", err)
	}
}

func TestRetireLoadsAndRetiresLegacyDataWithARetiredChild(t *testing.T) {
	// Stored before ADR 0017: an active CASE over a retired EACH. It must still load, the
	// retired EACH stays a no-change retirement and the CASE retires.
	to := t1
	defs := []PackLevelDef{
		RehydratePackLevelDef(PackLevelSpec{Level: PackLevelEach, GTIN: gtinEach, UnitsPerPack: 1}, nil, t0, &to),
		RehydratePackLevelDef(PackLevelSpec{Level: PackLevelCase, GTIN: gtinCase, ChildGTIN: gtinEach, QtyOfChild: 12, UnitsPerPack: 12}, nil, t0, nil),
	}
	p := RehydrateWithPackaging("SKU-1", "battery", nil, "", PhysicalProfile{}, RehydratePackagingHierarchy(defs), 4)
	if len(p.PackLevels().Levels()) != 2 {
		t.Fatalf("levels = %v", p.PackLevels().Levels())
	}
	if events, err := p.RetirePackLevel(PackLevelEach, "x", t2); err != nil || events != nil {
		t.Fatalf("retired EACH again: events=%v err=%v, want no change", events, err)
	}
	if _, err := p.RetirePackLevel(PackLevelCase, "x", t2); err != nil {
		t.Fatalf("retire the CASE over a retired EACH: %v", err)
	}
}
