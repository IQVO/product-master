package usecases_test

import (
	"slices"

	"pgregory.net/rapid"

	"github.com/claudioed/product-master/internal/application/repository"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// DeclarePackLevel in the product service model: the cross-SKU GTIN rule (the use case's own
// invariant) plus the aggregate's rules, and an `advance` action that runs the next legal
// declaration on a registered SKU so the deep chains (an active PALLET, supersedes) are reached.

func (h *svcHarness) declarePack(t *rapid.T) {
	sku := svcDrawSKU(t)
	in := h.drawPackInput(t, sku)
	h.last = func(t *rapid.T) { h.declarePackOne(t, sku, in) }
	h.declarePackOne(t, sku, in)
}

func (h *svcHarness) advance(t *rapid.T) {
	sku := rapid.SampledFrom(svcSKUs).Draw(t, "advanceSKU")
	if _, ok := h.m.products[sku]; !ok {
		h.registerOne(t, sku, "battery")
		return
	}
	in := usecases.PackLevelInput{Level: "EACH", GTIN: h.freshGTIN(t)}
	var top *svcLevel
	for _, level := range svcLevels {
		if l := h.m.active(sku, level); l != nil {
			top = l
		}
	}
	switch {
	case top == nil:
	case top.level == "PALLET":
		in = h.drawPackInput(t, sku)
	default:
		in = usecases.PackLevelInput{Level: svcLevels[svcRank[top.level]+rapid.IntRange(0, 3-svcRank[top.level]).Draw(t, "skip")], GTIN: in.GTIN, ChildGTIN: top.gtin, QtyOfChild: rapid.SampledFrom([]int{2, 3}).Draw(t, "advanceQty")}
	}
	h.last = func(t *rapid.T) { h.declarePackOne(t, sku, in) }
	h.declarePackOne(t, sku, in)
}

// freshGTIN prefers a pool GTIN no SKU holds yet.
func (h *svcHarness) freshGTIN(t *rapid.T) string {
	var free []string
	for _, g := range svcGTINs {
		if h.m.byGTIN(g) == nil {
			free = append(free, g)
		}
	}
	if len(free) > 0 && rapid.IntRange(0, 4).Draw(t, "fresh") > 0 {
		return rapid.SampledFrom(free).Draw(t, "freeGTIN")
	}
	return rapid.SampledFrom(svcGTINs).Draw(t, "poolGTIN")
}

// drawPackInput: the same declaration as an existing level again (a no-op, a retired or another
// SKU's GTIN), or a new level over an active child of sku, with at most one defect.
func (h *svcHarness) drawPackInput(t *rapid.T, sku string) usecases.PackLevelInput {
	if len(h.m.levels) > 0 && rapid.IntRange(0, 2).Draw(t, "again") == 0 {
		l := rapid.SampledFrom(h.m.levels).Draw(t, "againLevel")
		in := usecases.PackLevelInput{Level: l.level, GTIN: l.gtin, ChildGTIN: l.child, QtyOfChild: l.qty}
		if l.level != "EACH" && rapid.IntRange(0, 2).Draw(t, "otherQty") == 0 {
			in.QtyOfChild++
		}
		return in
	}
	in := usecases.PackLevelInput{Level: rapid.SampledFrom(svcLevels).Draw(t, "level"), GTIN: h.freshGTIN(t)}
	if in.Level != "EACH" {
		in.QtyOfChild = rapid.SampledFrom([]int{2, 3}).Draw(t, "qty")
		in.ChildGTIN = rapid.SampledFrom(svcGTINs).Draw(t, "anyChild")
		var below []string
		for _, l := range h.m.levels {
			if l.sku == sku && l.active && svcRank[l.level] < svcRank[in.Level] {
				below = append(below, l.gtin)
			}
		}
		if len(below) > 0 && rapid.IntRange(0, 3).Draw(t, "realChild") > 0 {
			in.ChildGTIN = rapid.SampledFrom(below).Draw(t, "child")
		}
	}
	svcDefect(t, &in)
	return in
}

// svcDefect injects at most one defect (in a third of the draws).
func svcDefect(t *rapid.T, in *usecases.PackLevelInput) {
	switch rapid.IntRange(0, 11).Draw(t, "defect") {
	case 0:
		in.Level = "BOX"
	case 1:
		in.GTIN = rapid.SampledFrom([]string{"123", svcVarGTN}).Draw(t, "badGTIN")
	case 2:
		in.QtyOfChild = 1
	case 3:
		in.ChildGTIN = ""
	}
}

func (h *svcHarness) declarePackOne(t *rapid.T, sku string, in usecases.PackLevelInput) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, created, events, want := next.predictDeclare(sku, in)
	res, err := (&usecases.DeclarePackLevel{Writer: h.w}).Handle(h.ctx, usecases.DeclarePackLevelCommand{SKU: sku, PackLevelInput: in})
	if want == nil {
		if res.Created != created || res.Product.Version() != next.products[sku].version {
			t.Fatalf("%s: created=%v v%d, model created=%v v%d", label, res.Created, res.Product.Version(), created, next.products[sku].version)
		}
		svcCheckDef(t, in.GTIN, res.Def, next.byGTIN(in.GTIN))
	}
	h.expect(t, label, before, err, want, events, next)
}

// predictDeclare follows the use case: the raw input, the product, the GTIN's owner across SKUs,
// then the aggregate (shape, a held GTIN, a new GTIN).
func (m *svcModel) predictDeclare(sku string, in usecases.PackLevelInput) (string, bool, []svcEvent, error) {
	_, ok := m.products[sku]
	owner := m.byGTIN(in.GTIN)
	switch {
	case sku == "bad sku":
		return "declare:invalid-input", false, nil, product.ErrInvalidSKU
	case svcRank[in.Level] == 0:
		return "declare:invalid-input", false, nil, product.ErrInvalidPackLevel
	case in.GTIN == svcVarGTN:
		return "declare:invalid-input", false, nil, product.ErrVariableMeasureUnsupported
	case !slices.Contains(svcGTINs, in.GTIN):
		return "declare:invalid-input", false, nil, product.ErrInvalidGTIN
	case !ok:
		return "declare:not-found", false, nil, repository.ErrProductNotFound
	case owner != nil && owner.sku != sku:
		return "declare:other-sku", false, nil, product.ErrGtinAlreadyAssigned
	}
	if label, err := svcShape(in); err != nil {
		return label, false, nil, err
	}
	if owner != nil {
		return m.predictHeld(owner, in)
	}
	return m.predictNewLevel(sku, in)
}

// svcShape is the aggregate's check of the spec alone: an EACH has no child, a higher level has at
// least two children and names its child level.
func svcShape(in usecases.PackLevelInput) (string, error) {
	switch {
	case in.Level == "EACH" && (in.QtyOfChild != 0 || in.ChildGTIN != ""):
		return "declare:shape", product.ErrInvalidPackQuantity
	case in.Level != "EACH" && in.QtyOfChild < 2:
		return "declare:shape", product.ErrInvalidPackQuantity
	case in.Level != "EACH" && in.ChildGTIN == "":
		return "declare:order", product.ErrPackLevelOrder
	}
	return "", nil
}

func (m *svcModel) predictHeld(l *svcLevel, in usecases.PackLevelInput) (string, bool, []svcEvent, error) {
	switch {
	case l.level != in.Level || !l.active:
		return "declare:assigned", false, nil, product.ErrGtinAlreadyAssigned
	case l.child != in.ChildGTIN || l.qty != in.QtyOfChild:
		return "declare:immutable", false, nil, product.ErrPackQuantityImmutable
	}
	return "declare:noop", false, nil, nil
}

func (m *svcModel) predictNewLevel(sku string, in usecases.PackLevelInput) (string, bool, []svcEvent, error) {
	units := 1
	if in.Level != "EACH" {
		c := m.byGTIN(in.ChildGTIN)
		if c == nil || c.sku != sku || !c.active || svcRank[c.level] >= svcRank[in.Level] {
			return "declare:order", false, nil, product.ErrPackLevelOrder
		}
		units = in.QtyOfChild * c.units
	}
	created := !slices.ContainsFunc(m.levels, func(l *svcLevel) bool { return l.sku == sku && l.level == in.Level })
	p := m.products[sku]
	label, events := "declare:new", []svcEvent(nil)
	if old := m.active(sku, in.Level); old != nil {
		old.active = false
		p.version++
		label = "declare:supersede"
		events = append(events, svcEvent{name: "ProductPackLevelRetired", sku: sku, version: p.version, data: map[string]any{"reason": "superseded", "level": in.Level, "gtin": old.gtin}})
	}
	m.levels = append(m.levels, &svcLevel{sku: sku, level: in.Level, gtin: in.GTIN, child: in.ChildGTIN, qty: in.QtyOfChild, units: units, active: true})
	p.version++
	return label, created, append(events, svcEvent{name: "ProductPackLevelDeclared", sku: sku, version: p.version, data: map[string]any{"level": in.Level, "gtin": in.GTIN, "units_per_pack": float64(units)}}), nil
}
