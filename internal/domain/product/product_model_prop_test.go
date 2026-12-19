package product

import (
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/product-master/internal/domain/shared/gs1"
)

// The model-based test of the Product aggregate (fleet standard section 2): every public command
// (ChangeDescription, Classify, DeclareDimensions, RecordMeasurement, DeclarePackLevel,
// RetirePackLevel, RecordPackLevelMeasurement) runs in random order against an independent model
// made of plain values (the description, the classification and its source, the declared
// dimensions, the latest reading, and a list of pack levels in declaration order). The model
// predicts every refusal in the documented rule order (errors.Is), every no-op, and every emitted
// event exactly (name, version, time, payload); a refused command must leave the product and the
// version unchanged. The invariant action compares every getter with the model, rebuilds the
// product through the Rehydrate* functions (the repository's path) and checks the rebuilt one
// reads the same. The generator draws the next VALID pack-level step and then injects at most one
// fault, plus an `advance` action that runs the real next legal declaration, so the deep states
// (an active PALLET, superseded and retired levels, pack measurements) are reached at rapid's
// default 100 checks (TestProductModelPropCoverage).

const pmSKU SKU = "SKU-MODEL"

var (
	pmZone   = time.FixedZone("BRT", -3*60*60)
	pmGTIN6  = mustGTIN("6400638133393")
	pmGTIN7  = mustGTIN("7400638133393")
	pmPool   = []gs1.GTIN{gtinEach, gtinInner, gtinCase, gtinCase2, gtinPlt, gtinOther, pmGTIN6, pmGTIN7}
	pmLevels = []PackLevel{PackLevelEach, PackLevelInner, PackLevelCase, PackLevelPallet}
	pmRank   = map[PackLevel]int{PackLevelEach: 1, PackLevelInner: 2, PackLevelCase: 3, PackLevelPallet: 4}

	pmDescriptions = []string{"battery", "battery 12V", "", strings.Repeat("é", MaxDescriptionLength), strings.Repeat("é", MaxDescriptionLength+1), "bell\x07", "tab\there"}
	pmReasons      = []string{"discontinued", "", strings.Repeat("r", MaxReasonChars), strings.Repeat("r", MaxReasonChars+1), "nul\x00"}
	pmWeights      = []int64{1, 9, 10, 11, 100, 1000}
	pmDevices      = []string{"", "scale-1"}
)

// pmClassifications are valid classifications; the last two are the same set in another order.
var pmClassifications = []Classification{
	mustClass([]HandlingTag{Hazmat}, NoTemperatureClass, 3),
	mustClass([]HandlingTag{Fragile}, NoTemperatureClass, 0),
	mustClass([]HandlingTag{TemperatureSensitive}, Chilled, 0),
	mustClass([]HandlingTag{Hazmat, Fragile}, NoTemperatureClass, 0),
	mustClass([]HandlingTag{Fragile, Hazmat}, NoTemperatureClass, 0),
}

func mustClass(tags []HandlingTag, temp TemperatureClass, dot DOTHazardClass) Classification {
	c, err := NewClassification(tags, temp, dot)
	if err != nil {
		panic(err)
	}
	return c
}

// pmReading is the model of one measurement.
type pmReading struct {
	dims   UnitDimensions
	at     time.Time
	device string
}

// pmLevel is the model of one declared pack level.
type pmLevel struct {
	level               PackLevel
	gtin, child         gs1.GTIN
	qty, units          int
	dims                *UnitDimensions
	reading             *pmReading
	orderable, despatch bool
	from                time.Time
	to                  *time.Time
}

// pmModel is the model of the whole product.
type pmModel struct {
	version  int64
	desc     string
	class    *Classification
	source   ClassificationSource
	declared *UnitDimensions
	reading  *pmReading
	levels   []*pmLevel
}

func (m pmModel) clone() pmModel {
	out := m
	out.levels = make([]*pmLevel, len(m.levels))
	for i, l := range m.levels {
		c := *l
		out.levels[i] = &c
	}
	return out
}

func (m pmModel) byGTIN(g gs1.GTIN) *pmLevel {
	for _, l := range m.levels {
		if l.gtin == g {
			return l
		}
	}
	return nil
}

func (m pmModel) active(level PackLevel) *pmLevel {
	for _, l := range m.levels {
		if l.level == level && l.to == nil {
			return l
		}
	}
	return nil
}

// childWeight is the known weight of the child level: its measured weight, else its declared
// weight, else (for an EACH child) the product's measured, else declared, unit weight.
func (m pmModel) childWeight(child gs1.GTIN) (int64, bool) {
	l := m.byGTIN(child)
	switch {
	case l == nil:
		return 0, false
	case l.reading != nil:
		return l.reading.dims.weightG, true
	case l.dims != nil:
		return l.dims.weightG, true
	case l.level != PackLevelEach:
		return 0, false
	case m.reading != nil:
		return m.reading.dims.weightG, true
	case m.declared != nil:
		return m.declared.weightG, true
	}
	return 0, false
}

// belowContents reports whether weight is under qty x the known child weight.
func (m pmModel) belowContents(child gs1.GTIN, qty int, weight int64) bool {
	w, ok := m.childWeight(child)
	return ok && weight < int64(qty)*w
}

func pmNorm(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

func pmMeasurement(r *pmReading) *Measurement {
	if r == nil {
		return nil
	}
	return &Measurement{dimensions: r.dims, measuredAt: r.at, deviceID: r.device}
}

func pmDims(d *UnitDimensions) *UnitDimensions {
	if d == nil {
		return nil
	}
	c := *d
	return &c
}

// def is the PackLevelDef the model expects for l.
func (l *pmLevel) def() PackLevelDef {
	var to *time.Time
	if l.to != nil {
		c := *l.to
		to = &c
	}
	return PackLevelDef{
		level: l.level, gtin: l.gtin, childGTIN: l.child, qtyOfChild: l.qty, unitsPerPack: l.units,
		declared: pmDims(l.dims), measured: pmMeasurement(l.reading), isOrderable: l.orderable, isDespatchUnit: l.despatch,
		effectiveFrom: l.from, effectiveTo: to,
	}
}

func (m pmModel) profile() PhysicalProfile {
	return PhysicalProfile{declared: pmDims(m.declared), measured: pmMeasurement(m.reading)}
}

func (m pmModel) header(now time.Time) Header {
	return Header{SKU: pmSKU, Version: m.version, At: now.UTC()}
}

// pmHarness drives one product against its model.
type pmHarness struct {
	p     *Product
	m     pmModel
	clock time.Time
	cov   *modelCoverage
}

// now advances the clock (minutes plus sub-microsecond noise) and answers it in UTC or another zone.
func (h *pmHarness) now(t *rapid.T) time.Time {
	h.clock = h.clock.Add(time.Duration(rapid.IntRange(0, 180).Draw(t, "minutes"))*time.Minute + time.Duration(rapid.IntRange(0, 999).Draw(t, "nanos")))
	if rapid.Bool().Draw(t, "zoned") {
		return h.clock.In(pmZone)
	}
	return h.clock
}

// expect compares one command's outcome with the prediction. want != nil: the command must be
// refused with want and change nothing. Otherwise it must answer exactly the expected events and
// the model moves to next.
func (h *pmHarness) expect(t *rapid.T, label string, events []Event, err, want error, expected []Event, next pmModel) {
	h.cov.ran(label)
	switch {
	case want != nil && (!errors.Is(err, want) || events != nil):
		t.Fatalf("%s: got events=%v err=%v, want refusal %v", label, events, err, want)
	case want == nil && err != nil:
		t.Fatalf("%s: unexpected error %v", label, err)
	case want == nil && !reflect.DeepEqual(events, expected):
		t.Fatalf("%s: events\n got %#v\nwant %#v", label, events, expected)
	case want == nil:
		h.m = next
	}
	h.check(t)
}

func pmStart(t *rapid.T, cov *modelCoverage) *pmHarness {
	h := &pmHarness{clock: t0.Add(123 * time.Nanosecond), cov: cov}
	if rapid.IntRange(0, 3).Draw(t, "startLegacy") == 0 {
		c := rapid.SampledFrom(pmClassifications).Draw(t, "legacyClass")
		v := rapid.Int64Range(1, 5).Draw(t, "legacyVersion")
		stored, model := c, c
		h.p = Rehydrate(pmSKU, "imported", &stored, SourceLegacyImport, PhysicalProfile{}, v)
		h.m = pmModel{version: v, desc: "imported", class: &model, source: SourceLegacyImport}
		cov.ran("start:legacy")
		return h
	}
	for range 3 {
		if h.register(t) {
			return h
		}
	}
	now := h.now(t)
	p, events, err := Register(pmSKU, "battery", now)
	if err != nil || len(events) != 1 {
		t.Fatalf("register: %v %v", events, err)
	}
	h.p, h.m = p, pmModel{version: 1, desc: "battery"}
	return h
}

// register tries Register with a drawn SKU and description; false when the model predicted (and
// got) a refusal.
func (h *pmHarness) register(t *rapid.T) bool {
	raw := rapid.SampledFrom([]string{string(pmSKU), "", "a b", "x/y", strings.Repeat("s", MaxSKULength+1)}).Draw(t, "sku")
	desc := rapid.SampledFrom(pmDescriptions).Draw(t, "registerDescription")
	now := h.now(t)
	p, events, err := Register(SKU(raw), desc, now)
	var want error
	switch {
	case raw != string(pmSKU):
		want = ErrInvalidSKU
	case !pmValidText(desc, MaxDescriptionLength, true):
		want = ErrInvalidDescription
	}
	if want != nil {
		h.cov.ran("register:refused")
		if !errors.Is(err, want) || p != nil || events != nil {
			t.Fatalf("Register(%q, %q) = %v %v %v, want %v", raw, desc, p, events, err, want)
		}
		return false
	}
	wantEvents := []Event{ProductRegistered{Header: Header{SKU: pmSKU, Version: 1, At: now.UTC()}, Description: desc}}
	if err != nil || !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("Register: %#v %v, want %#v", events, err, wantEvents)
	}
	h.p, h.m = p, pmModel{version: 1, desc: desc}
	h.cov.ran("register:ok")
	h.check(t)
	return true
}

// pmValidText is the documented text rule: at most max runes, no control character (and, unless
// emptyOK, not empty).
func pmValidText(s string, maxRunes int, emptyOK bool) bool {
	if (s == "" && !emptyOK) || len([]rune(s)) > maxRunes {
		return false
	}
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			return false
		}
	}
	return true
}

func (h *pmHarness) describe(t *rapid.T) {
	desc := rapid.SampledFrom(pmDescriptions).Draw(t, "description")
	now := h.now(t)
	events, err := h.p.ChangeDescription(desc, now)
	next := h.m.clone()
	switch {
	case !pmValidText(desc, MaxDescriptionLength, true):
		h.expect(t, "describe:invalid", events, err, ErrInvalidDescription, nil, next)
	case desc == h.m.desc:
		h.expect(t, "describe:noop", events, err, nil, nil, next)
	default:
		next.desc = desc
		next.version++
		h.expect(t, "describe:ok", events, err, nil, []Event{ProductDescriptionChanged{Header: next.header(now), Description: desc}}, next)
	}
}

func pmSameClass(a, b Classification) bool {
	return slices.Equal(a.Tags(), b.Tags()) && a.TemperatureClass() == b.TemperatureClass() && a.DOTHazardClass() == b.DOTHazardClass()
}

func (h *pmHarness) classify(t *rapid.T) {
	c := rapid.SampledFrom(pmClassifications).Draw(t, "classification")
	now := h.now(t)
	events, err := h.p.Classify(c, now)
	next := h.m.clone()
	if h.m.class != nil && h.m.source == SourceNative && pmSameClass(*h.m.class, c) {
		h.expect(t, "classify:noop", events, err, nil, nil, next)
		return
	}
	label := "classify:ok"
	if h.m.source == SourceLegacyImport {
		label = "classify:confirm-legacy"
	}
	cc := c
	next.class, next.source = &cc, SourceNative
	next.version++
	h.expect(t, label, events, err, nil, []Event{ProductClassified{Header: next.header(now), Classification: c, Source: SourceNative}}, next)
}

func pmDrawDims(t *rapid.T, label string, weights []int64) UnitDimensions {
	l := rapid.Int64Range(1, 2).Draw(t, label+"L")
	return mustDims(l, 1, rapid.Int64Range(1, 2).Draw(t, label+"H"), rapid.SampledFrom(weights).Draw(t, label+"G"))
}

func (h *pmHarness) declareDims(t *rapid.T) {
	d := pmDrawDims(t, "unit", pmWeights)
	if h.m.declared != nil && rapid.IntRange(0, 2).Draw(t, "sameDims") == 0 {
		d = *h.m.declared
	}
	now := h.now(t)
	events := h.p.DeclareDimensions(d, now)
	next := h.m.clone()
	if h.m.declared != nil && *h.m.declared == d {
		h.expect(t, "dims:noop", events, nil, nil, nil, next)
		return
	}
	next.declared = &d
	next.version++
	h.expect(t, "dims:ok", events, nil, nil, []Event{ProductDimensionsDeclared{Header: next.header(now), Profile: next.profile()}}, next)
}

// drawReading draws a measurement taken at or before now; in a quarter of the draws it reuses the
// current reading's time (a correction, or the same reading again).
func (h *pmHarness) drawReading(t *rapid.T, cur *pmReading, now time.Time, weights []int64) (Measurement, pmReading) {
	at := now.Add(-rapid.SampledFrom([]time.Duration{0, time.Nanosecond, time.Microsecond, time.Hour, 5 * time.Hour, 30 * time.Hour}).Draw(t, "age"))
	reuse := 5
	if cur != nil {
		reuse = rapid.IntRange(0, 5).Draw(t, "reuse")
	}
	switch reuse {
	case 0, 1:
		at = cur.at.In(pmZone)
	case 2:
		at = cur.at.Add(-time.Microsecond)
	}
	r := pmReading{dims: pmDrawDims(t, "reading", weights), at: pmNorm(at), device: rapid.SampledFrom(pmDevices).Draw(t, "device")}
	if reuse == 0 {
		r.dims, r.device = cur.dims, cur.device
	}
	m, err := NewMeasurement(r.dims, at, r.device, now)
	if err != nil {
		t.Fatalf("NewMeasurement: %v", err)
	}
	return m, r
}

func (h *pmHarness) measure(t *rapid.T) {
	now := h.now(t)
	meas, r := h.drawReading(t, h.m.reading, now, pmWeights)
	events, err := h.p.RecordMeasurement(meas, now)
	next := h.m.clone()
	switch cur := h.m.reading; {
	case cur != nil && r.at.Before(cur.at):
		h.expect(t, "measure:stale", events, err, ErrStaleMeasurement, nil, next)
	case cur != nil && *cur == r:
		h.expect(t, "measure:noop", events, err, nil, nil, next)
	default:
		next.reading = &r
		next.version++
		h.expect(t, "measure:ok", events, err, nil, []Event{ProductMeasured{Header: next.header(now), Profile: next.profile()}}, next)
	}
}

func (h *pmHarness) retire(t *rapid.T) {
	level := rapid.SampledFrom(append(slices.Clone(pmLevels), "BOX")).Draw(t, "retireLevel")
	h.retireAt(t, level, rapid.SampledFrom(pmReasons).Draw(t, "reason"))
}

func (h *pmHarness) retireAt(t *rapid.T, level PackLevel, reason string) {
	now := h.now(t)
	events, err := h.p.RetirePackLevel(level, reason, now)
	next := h.m.clone()
	switch {
	case pmRank[level] == 0:
		h.expect(t, "retire:invalid-level", events, err, ErrInvalidPackLevel, nil, next)
	case !pmValidText(reason, MaxReasonChars, false):
		h.expect(t, "retire:invalid-reason", events, err, ErrInvalidReason, nil, next)
	case next.active(level) != nil && next.activeParentOf(next.active(level)):
		h.expect(t, "retire:in-use", events, err, ErrPackLevelInUse, nil, next)
	case next.active(level) != nil:
		ev := next.endDate(next.active(level), reason, now)
		h.expect(t, "retire:ok", events, err, nil, []Event{ev}, next)
	case slices.ContainsFunc(h.m.levels, func(l *pmLevel) bool { return l.level == level }):
		h.expect(t, "retire:noop", events, err, nil, nil, next)
	default:
		h.expect(t, "retire:notfound", events, err, ErrPackLevelNotFound, nil, next)
	}
}

// activeParentOf: an active level of the model names l as its child (ADR 0017: retirement is
// refused then, top-down only).
func (m *pmModel) activeParentOf(l *pmLevel) bool {
	return slices.ContainsFunc(m.levels, func(p *pmLevel) bool { return p.to == nil && p.child == l.gtin })
}

// endDate closes l in the model and answers the Retired event.
func (m *pmModel) endDate(l *pmLevel, reason string, now time.Time) Event {
	to := pmNorm(now)
	l.to = &to
	m.version++
	return ProductPackLevelRetired{Header: m.header(now), Level: l.level, GTIN: l.gtin, EffectiveTo: to, Reason: reason}
}

func (h *pmHarness) measurePack(t *rapid.T) {
	level := rapid.SampledFrom(append(slices.Clone(pmLevels), "BOX")).Draw(t, "measureLevel")
	if measured := h.m.measuredLevels(); len(measured) > 0 && rapid.Bool().Draw(t, "remeasure") {
		level = rapid.SampledFrom(measured).Draw(t, "measuredLevel")
	}
	now := h.now(t)
	var cur *pmReading
	weights := pmWeights
	if l := h.m.active(level); l != nil {
		cur = l.reading
		weights = pmBoundaryWeights(h.m, l.child, l.qty)
	}
	meas, r := h.drawReading(t, cur, now, weights)
	events, err := h.p.RecordPackLevelMeasurement(level, meas, now)
	next := h.m.clone()
	l := next.active(level)
	switch {
	case pmRank[level] == 0:
		h.expect(t, "packmeasure:invalid-level", events, err, ErrInvalidPackLevel, nil, next)
	case l == nil:
		h.expect(t, "packmeasure:notfound", events, err, ErrPackLevelNotFound, nil, next)
	case cur != nil && r.at.Before(cur.at):
		h.expect(t, "packmeasure:stale", events, err, ErrStaleMeasurement, nil, next)
	case cur != nil && *cur == r:
		h.expect(t, "packmeasure:noop", events, err, nil, nil, next)
	case h.m.belowContents(l.child, l.qty, r.dims.weightG):
		h.expect(t, "packmeasure:below", events, err, ErrPackDimensionsBelowContents, nil, next)
	default:
		l.reading = &r
		next.version++
		ev := ProductPackLevelMeasured{Header: next.header(now), Level: level, GTIN: l.gtin, Measurement: *pmMeasurement(&r)}
		h.expect(t, "packmeasure:ok", events, err, nil, []Event{ev}, next)
	}
}

// measuredLevels are the active levels that already carry a measurement.
func (m pmModel) measuredLevels() []PackLevel {
	var out []PackLevel
	for _, l := range m.levels {
		if l.to == nil && l.reading != nil {
			out = append(out, l.level)
		}
	}
	return out
}

// pmBoundaryWeights offers the weights around qty x the known child weight (the contents rule's
// boundary) next to the usual ones.
func pmBoundaryWeights(m pmModel, child gs1.GTIN, qty int) []int64 {
	w, ok := m.childWeight(child)
	if !ok || qty == 0 {
		return pmWeights
	}
	need := int64(qty) * w
	var out []int64
	for _, g := range []int64{need - 1, need, need + 1, 1000} {
		if g >= 1 && g <= MaxWeightG {
			out = append(out, g)
		}
	}
	return out
}

func (h *pmHarness) states() []string {
	var out []string
	for _, l := range h.m.levels {
		state := "active:"
		if l.to != nil {
			state = "retired:"
		}
		out = append(out, state+string(l.level))
		if l.reading != nil {
			out = append(out, "pack:measured")
		}
	}
	if h.m.class != nil {
		out = append(out, "classified:"+string(h.m.source))
	}
	if h.m.declared != nil && h.m.reading != nil {
		out = append(out, "profile:both")
	}
	if pmDiscrepancy(h.m) {
		out = append(out, "profile:discrepancy")
	}
	return out
}

// pmDiscrepancy is ADR 0002's rule: declared and measured both present and the volume or the
// weight off by more than 10 % of the declared value.
func pmDiscrepancy(m pmModel) bool {
	if m.declared == nil || m.reading == nil {
		return false
	}
	off := func(declared, measured int64) bool {
		d := measured - declared
		if d < 0 {
			d = -d
		}
		return 10*d > declared
	}
	d, r := *m.declared, m.reading.dims
	return off(d.lengthMm*d.widthMm*d.heightMm, r.lengthMm*r.widthMm*r.heightMm) || off(d.weightG, r.weightG)
}

// pmView is everything the getters say about a product.
type pmView struct {
	SKU         SKU
	Desc        string
	Version     int64
	Classified  bool
	ClassErr    error
	Tags        []HandlingTag
	Temp        TemperatureClass
	DOT         DOTHazardClass
	Source      ClassificationSource
	Declared    *UnitDimensions
	Measured    *Measurement
	Effective   *UnitDimensions
	EffSource   EffectiveSource
	Discrepancy bool
	Levels      []PackLevelDef
	Active      map[PackLevel]PackLevelDef
	ByGTIN      map[gs1.GTIN]PackLevelDef
}

func pmViewOf(p *Product) pmView {
	v := pmView{SKU: p.SKU(), Desc: p.Description(), Version: p.Version(), Classified: p.IsClassified(), Active: map[PackLevel]PackLevelDef{}, ByGTIN: map[gs1.GTIN]PackLevelDef{}}
	c, src, err := p.Classification()
	v.ClassErr, v.Tags, v.Temp, v.DOT, v.Source = err, c.Tags(), c.TemperatureClass(), c.DOTHazardClass(), src
	prof := p.PhysicalProfile()
	if d, ok := prof.Declared(); ok {
		v.Declared = &d
	}
	if m, ok := prof.Measured(); ok {
		v.Measured = &m
	}
	if e, ok := prof.Effective(); ok {
		v.Effective = &e
	}
	v.EffSource, v.Discrepancy, v.Levels = prof.EffectiveSource(), prof.Discrepancy(), p.PackLevels().Levels()
	for _, l := range pmLevels {
		if d, ok := p.PackLevels().Active(l); ok {
			v.Active[l] = d
		}
	}
	for _, g := range append(slices.Clone(pmPool), gtinVar, gs1.GTIN{}) {
		if d, ok := p.PackLevels().ByGTIN(g); ok {
			v.ByGTIN[g] = d
		}
	}
	return v
}

func (m pmModel) view() pmView {
	v := pmView{SKU: pmSKU, Desc: m.desc, Version: m.version, Classified: m.class != nil, ClassErr: ErrNotClassified, Tags: []HandlingTag{}, Active: map[PackLevel]PackLevelDef{}, ByGTIN: map[gs1.GTIN]PackLevelDef{}}
	if m.class != nil {
		v.ClassErr, v.Tags, v.Temp, v.DOT, v.Source = nil, m.class.Tags(), m.class.TemperatureClass(), m.class.DOTHazardClass(), m.source
	}
	v.Declared, v.Measured, v.EffSource = pmDims(m.declared), pmMeasurement(m.reading), EffectiveNone
	switch {
	case m.reading != nil:
		v.Effective, v.EffSource = pmDims(&m.reading.dims), EffectiveMeasured
	case m.declared != nil:
		v.Effective, v.EffSource = pmDims(m.declared), EffectiveDeclared
	}
	v.Discrepancy = pmDiscrepancy(m)
	ordered := slices.Clone(m.levels)
	sort.SliceStable(ordered, func(i, j int) bool { return pmRank[ordered[i].level] < pmRank[ordered[j].level] })
	for _, l := range ordered {
		v.Levels = append(v.Levels, l.def())
		v.ByGTIN[l.gtin] = l.def()
		if l.to == nil {
			v.Active[l.level] = l.def()
		}
	}
	return v
}

// check is the invariant: the getters equal the model, and a product rebuilt from its getters
// through the Rehydrate* functions reads the same.
func (h *pmHarness) check(t *rapid.T) {
	want, got := h.m.view(), pmViewOf(h.p)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("product drifted from the model\n got %#v\nwant %#v", got, want)
	}
	var class *Classification
	c, src, err := h.p.Classification()
	if err == nil {
		cc := RehydrateClassification(c.Tags(), c.TemperatureClass(), c.DOTHazardClass())
		class = &cc
	}
	prof := h.p.PhysicalProfile()
	var declared *UnitDimensions
	if d, ok := prof.Declared(); ok {
		declared = &d
	}
	var measured *Measurement
	if m, ok := prof.Measured(); ok {
		measured = &m
	}
	rebuilt := RehydrateWithPackaging(h.p.SKU(), h.p.Description(), class, src, RehydratePhysicalProfile(declared, measured),
		RehydratePackagingHierarchy(h.p.PackLevels().Levels()), h.p.Version())
	if again := pmViewOf(rebuilt); !reflect.DeepEqual(again, want) {
		t.Fatalf("rehydrated product differs\n got %#v\nwant %#v", again, want)
	}
}

func (h *pmHarness) actions() map[string]func(*rapid.T) {
	return map[string]func(*rapid.T){
		"describe": h.describe, "classify": h.classify, "dims": h.declareDims, "measure": h.measure,
		"declare": h.declareDrawn, "advance": h.advance, "retire": h.retire, "measurePack": h.measurePack,
	}
}

func runProductModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := pmStart(t, cov)
		h.check(t)
		cov.repeat(t, h.actions(), h.check, h.states)
	})
}

// TestProductModelProp: every Product command, legal and illegal, in random order keeps the
// aggregate equal to its model, with exactly the predicted events.
func TestProductModelProp(t *testing.T) {
	runProductModel(t, nil)
}

// TestProductModelPropCoverage: the generator runs every command outcome (each refusal included)
// and reaches every pack level active and retired, a legacy and a native classification, a
// declared-versus-measured discrepancy and a pack measurement, at rapid's default 100 checks.
func TestProductModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runProductModel(t, cov)
	for _, label := range []string{
		"start:legacy", "register:ok", "register:refused",
		"describe:ok", "describe:noop", "describe:invalid",
		"classify:ok", "classify:noop", "classify:confirm-legacy",
		"dims:ok", "dims:noop", "measure:ok", "measure:noop", "measure:stale",
		"declare:new", "declare:supersede", "declare:change", "declare:noop",
		"declare:invalid-level", "declare:invalid-gtin", "declare:variable-measure", "declare:quantity",
		"declare:order", "declare:assigned", "declare:immutable", "declare:below-contents",
		"retire:ok", "retire:in-use", "retire:noop", "retire:notfound", "retire:invalid-level", "retire:invalid-reason",
		"packmeasure:ok", "packmeasure:noop", "packmeasure:stale", "packmeasure:notfound", "packmeasure:below", "packmeasure:invalid-level",
	} {
		cov.declare(label)
	}
	t.Logf("outcomes %v", cov.actions)
	cov.require(t,
		"active:EACH", "active:INNER", "active:CASE", "active:PALLET",
		"retired:EACH", "retired:INNER", "retired:CASE", "retired:PALLET",
		"classified:native", "classified:legacy-import", "profile:both", "profile:discrepancy", "pack:measured")
}
