package usecases_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/product-master/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/product-master/internal/adapters/outbound/kafka"
	"github.com/claudioed/product-master/internal/adapters/outbound/memory"
	"github.com/claudioed/product-master/internal/application/outbox"
	"github.com/claudioed/product-master/internal/application/repository"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
	"github.com/claudioed/product-master/internal/domain/shared/gs1"
)

// The model-based test of the product service (fleet standard section 2.8): RegisterProduct,
// ClassifyProduct, DeclareDimensions, RecordMeasurement, DeclarePackLevel, RetirePackLevel,
// RecordPackLevelMeasurement, ResolveGTIN and GetProduct driven in random order, across two SKUs,
// over the in-memory repository, outbox and unit of work with the REAL Kafka encoder. Every answer,
// refusal (errors.Is), repository state, registration metric and outbox row is checked against an
// independent model: each new outbox row is decoded with cloudevents.Decode and must be the
// predicted CloudEvents 1.0 event (type, source, subject, data version and the payload fields the
// model knows). The write routes are PUTs whose idempotency is "the same command again changes
// nothing": the `retry` action re-sends the previous command and the model predicts the same
// product, no second event and (for RegisterProduct) the unchanged outcome. The keyed POST route's
// Idempotency-Key replay is the router-level model (retire_idempotency_model_prop_test.go in the
// http adapter). A refused command must leave the outbox and the repository unchanged.

var (
	svcSKUs   = []string{"SKU-A", "SKU-B"}
	svcGTINs  = []string{svcGTIN("400638133393"), svcGTIN("1400638133393"), svcGTIN("2400638133393"), svcGTIN("3400638133393"), svcGTIN("5400638133393"), svcGTIN("590123412345")}
	svcVarGTN = svcGTIN("9400638133393")
	svcLevels = []string{"EACH", "INNER", "CASE", "PALLET"}
	svcRank   = map[string]int{"EACH": 1, "INNER": 2, "CASE": 3, "PALLET": 4}
	svcTags   = [][]string{{"Hazmat"}, {"Fragile"}, {"Hazmat", "Fragile"}, {"Fragile", "Hazmat"}, {"Sticky"}, {"Hazmat", "Hazmat"}, {}}
	svcDims   = []usecases.DimensionsInput{{LengthMm: 1, WidthMm: 1, HeightMm: 1, WeightG: 10}, {LengthMm: 2, WidthMm: 1, HeightMm: 1, WeightG: 10}, {LengthMm: 1, WidthMm: 1, HeightMm: 1, WeightG: 30}, {LengthMm: 1, WidthMm: 1, HeightMm: 1, WeightG: 1000}, {LengthMm: 0, WidthMm: 1, HeightMm: 1, WeightG: 1}, {LengthMm: 1, WidthMm: 1, HeightMm: 1, WeightG: 0}}
	svcAges   = []time.Duration{-time.Hour, 0, time.Hour, 30 * time.Hour}
)

func svcGTIN(payload string) string {
	g, err := gs1.NewGTIN(payload)
	if err != nil {
		panic(err)
	}
	return g.String()
}

const svcTypePrefix = "com.warehouse.wms.product-master.product."

type svcClock struct{ now time.Time }

func (c *svcClock) Now() time.Time { return c.now }

// svcReading is the model of one measurement.
type svcReading struct {
	at     time.Time
	dims   usecases.DimensionsInput
	device string
}

type svcLevel struct {
	sku, level, gtin, child string
	qty, units              int
	active                  bool
	reading                 *svcReading
}

type svcProduct struct {
	version  int64
	desc     string
	tags     []string // sorted set; nil = unclassified
	declared *usecases.DimensionsInput
	reading  *svcReading
}

// svcEvent is what the model expects one outbox row to be.
type svcEvent struct {
	name, sku string
	version   int64
	data      map[string]any
}

type svcModel struct {
	products map[string]*svcProduct
	levels   []*svcLevel // every declared level of every SKU, in declaration order
	metrics  []string
}

func (m svcModel) clone() svcModel {
	out := svcModel{products: map[string]*svcProduct{}, metrics: slices.Clone(m.metrics)}
	for k, p := range m.products {
		c := *p
		out.products[k] = &c
	}
	for _, l := range m.levels {
		c := *l
		out.levels = append(out.levels, &c)
	}
	return out
}

func (m svcModel) byGTIN(gtin string) *svcLevel {
	for _, l := range m.levels {
		if l.gtin == gtin {
			return l
		}
	}
	return nil
}

func (m svcModel) active(sku, level string) *svcLevel {
	for _, l := range m.levels {
		if l.sku == sku && l.level == level && l.active {
			return l
		}
	}
	return nil
}

// svcHarness drives the use cases against the model.
type svcHarness struct {
	ctx      context.Context
	products *memory.ProductRepo
	ob       *memory.OutboxRepo
	metrics  *fakeMetrics
	clock    *svcClock
	w        usecases.Writer
	m        svcModel
	cov      *modelCoverage
	last     func(*rapid.T)
}

func newSvcHarness(cov *modelCoverage) *svcHarness {
	products, ob := memory.NewProductRepo(), memory.NewOutboxRepo()
	h := &svcHarness{ctx: context.Background(), products: products, ob: ob, metrics: &fakeMetrics{}, clock: &svcClock{now: t0}, cov: cov, m: svcModel{products: map[string]*svcProduct{}}}
	h.w = usecases.Writer{Products: products, Outbox: ob, Encoder: kafka.NewEncoder(), UoW: memory.NewUnitOfWork(products, ob), Clock: h.clock}
	return h
}

func (h *svcHarness) tick(t *rapid.T) {
	h.clock.now = h.clock.now.Add(time.Duration(rapid.IntRange(1, 90).Draw(t, "minutes")) * time.Minute)
}

func svcDrawSKU(t *rapid.T) string {
	return rapid.SampledFrom([]string{"SKU-A", "SKU-B", "SKU-A", "SKU-B", "SKU-Z", "bad sku"}).Draw(t, "sku")
}

// expect checks one command against the prediction: want != nil is a refusal that changes nothing;
// otherwise the new outbox rows must be exactly events and the model moves to next.
func (h *svcHarness) expect(t *rapid.T, label string, outboxBefore int, err, want error, events []svcEvent, next svcModel) {
	h.cov.ran(label)
	rows := h.ob.Messages()[outboxBefore:]
	switch {
	case want != nil && !errors.Is(err, want):
		t.Fatalf("%s: err = %v, want %v", label, err, want)
	case want != nil && len(rows) != 0:
		t.Fatalf("%s: a refused command enqueued %d rows", label, len(rows))
	case want == nil && err != nil:
		t.Fatalf("%s: unexpected error %v", label, err)
	case want == nil:
		svcCheckRows(t, label, rows, events)
		h.m = next
	}
	h.check(t)
}

func svcCheckRows(t *rapid.T, label string, rows []outbox.Message, events []svcEvent) {
	if len(rows) != len(events) {
		t.Fatalf("%s: %d outbox rows, want %d (%v)", label, len(rows), len(events), events)
	}
	for i, row := range rows {
		svcCheckRow(t, label, i, row, events[i])
	}
}

func svcCheckRow(t *rapid.T, label string, i int, row outbox.Message, want svcEvent) {
	e, err := cloudevents.Decode(row.Value)
	if err != nil {
		t.Fatalf("%s: row %d is not a CloudEvent: %v", label, i, err)
	}
	if e.SpecVersion() != "1.0" || e.Type() != svcTypePrefix+want.name || e.Source() != "/warehouse/product-master" ||
		e.Subject() != want.sku || row.EventType != e.Type() || row.Subject != want.sku || e.ID() == "" || e.ID() != row.EventID {
		t.Fatalf("%s: row %d = %s %s %s %s (id %s/%s), want %s for %s", label, i, e.SpecVersion(), e.Type(), e.Source(), e.Subject(), e.ID(), row.EventID, want.name, want.sku)
	}
	var data map[string]any
	if err := json.Unmarshal(e.Data(), &data); err != nil {
		t.Fatalf("%s: data: %v", label, err)
	}
	if data["sku"] != want.sku || data["version"] != float64(want.version) {
		t.Fatalf("%s: row %d data %v, want sku %s version %d", label, i, data, want.sku, want.version)
	}
	for k, v := range want.data {
		if data[k] != v {
			t.Fatalf("%s: row %d data[%s] = %v, want %v (%v)", label, i, k, data[k], v, data)
		}
	}
}

// check compares the repository and the metrics with the model.
func (h *svcHarness) check(t *rapid.T) {
	for _, sku := range append(slices.Clone(svcSKUs), "SKU-Z") {
		want, ok := h.m.products[sku]
		got, err := h.products.Get(h.ctx, product.SKU(sku))
		if !ok {
			if !errors.Is(err, repository.ErrProductNotFound) {
				t.Fatalf("%s: got %v %v, want not found", sku, got, err)
			}
			continue
		}
		if err != nil || got.Version() != want.version || got.Description() != want.desc || !slices.Equal(svcTagsOf(got), want.tags) {
			t.Fatalf("%s: stored v%d %q %v (%v), model v%d %q %v", sku, got.Version(), got.Description(), svcTagsOf(got), err, want.version, want.desc, want.tags)
		}
		h.checkProfile(t, sku, got, want)
	}
	for _, g := range svcGTINs {
		h.checkGTIN(t, g)
	}
	if !slices.Equal(h.metrics.outcomes, h.m.metrics) {
		t.Fatalf("metrics %v, model %v", h.metrics.outcomes, h.m.metrics)
	}
}

func svcTagsOf(p *product.Product) []string {
	c, _, err := p.Classification()
	if err != nil {
		return nil
	}
	var out []string
	for _, tag := range c.Tags() {
		out = append(out, string(tag))
	}
	slices.Sort(out)
	return out
}

func (h *svcHarness) checkProfile(t *rapid.T, sku string, got *product.Product, want *svcProduct) {
	prof := got.PhysicalProfile()
	d, hasDeclared := prof.Declared()
	m, hasMeasured := prof.Measured()
	switch {
	case hasDeclared != (want.declared != nil) || hasMeasured != (want.reading != nil):
		t.Fatalf("%s: profile declared=%v measured=%v, model %v %v", sku, hasDeclared, hasMeasured, want.declared, want.reading)
	case hasDeclared && svcInput(d) != *want.declared:
		t.Fatalf("%s: declared %v, model %v", sku, d, *want.declared)
	case hasMeasured && (svcInput(m.Dimensions()) != want.reading.dims || !m.MeasuredAt().Equal(want.reading.at) || m.DeviceID() != want.reading.device):
		t.Fatalf("%s: measured %v, model %v", sku, m, *want.reading)
	}
}

func svcInput(d product.UnitDimensions) usecases.DimensionsInput {
	return usecases.DimensionsInput{LengthMm: d.LengthMm(), WidthMm: d.WidthMm(), HeightMm: d.HeightMm(), WeightG: d.WeightG()}
}

func (h *svcHarness) checkGTIN(t *rapid.T, g string) {
	want := h.m.byGTIN(g)
	res, err := (&usecases.ResolveGTIN{Products: h.products}).Handle(h.ctx, g)
	if want == nil {
		if !errors.Is(err, repository.ErrGtinNotFound) {
			t.Fatalf("resolve %s: %v %v, want not found", g, res, err)
		}
		return
	}
	if err != nil || string(res.SKU) != want.sku {
		t.Fatalf("resolve %s: %v %v, model %s", g, res.SKU, err, want.sku)
	}
	svcCheckDef(t, g, res.Def, want)
}

func svcCheckDef(t *rapid.T, g string, def product.PackLevelDef, want *svcLevel) {
	m, measured := def.Measurement()
	switch {
	case string(def.Level()) != want.level || def.Active() != want.active || def.UnitsPerPack() != want.units || def.QtyOfChild() != want.qty || def.ChildGTIN().String() != want.child:
		t.Fatalf("%s: def %s active=%v units=%d qty=%d child=%s, model %+v", g, def.Level(), def.Active(), def.UnitsPerPack(), def.QtyOfChild(), def.ChildGTIN(), *want)
	case measured != (want.reading != nil):
		t.Fatalf("%s: measured=%v, model %v", g, measured, want.reading)
	case measured && (svcInput(m.Dimensions()) != want.reading.dims || !m.MeasuredAt().Equal(want.reading.at)):
		t.Fatalf("%s: measurement %v, model %v", g, m, *want.reading)
	}
}

func (h *svcHarness) actions() map[string]func(*rapid.T) {
	return map[string]func(*rapid.T){
		"register": h.register, "classify": h.classify, "dims": h.declareDims, "measure": h.measure,
		"declare": h.declarePack, "retire": h.retire, "measurePack": h.measurePack, "get": h.get,
		"retry": h.retry, "advance": h.advance,
	}
}

func (h *svcHarness) retry(t *rapid.T) {
	if h.last == nil {
		return
	}
	h.cov.ran("retry:sent")
	h.last(t)
}

func (h *svcHarness) get(t *rapid.T) {
	sku := svcDrawSKU(t)
	p, err := (&usecases.GetProduct{Products: h.products}).Handle(h.ctx, sku)
	want, ok := h.m.products[sku]
	switch {
	case sku == "bad sku":
		if !errors.Is(err, product.ErrInvalidSKU) {
			t.Fatalf("get %q: %v", sku, err)
		}
	case !ok:
		if !errors.Is(err, repository.ErrProductNotFound) {
			t.Fatalf("get %q: %v", sku, err)
		}
	case err != nil || p.Version() != want.version:
		t.Fatalf("get %q: %v %v, model v%d", sku, p, err, want.version)
	}
	h.cov.ran("get")
}

func runSvcModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newSvcHarness(cov)
		for _, sku := range svcSKUs[:rapid.IntRange(0, 2).Draw(t, "warmup")] {
			h.registerOne(t, sku, "battery")
		}
		cov.repeat(t, h.actions(), h.check, h.states)
	})
}

// TestProductServiceModelProp: every use case, legal and illegal, in random order across two SKUs
// keeps the repository, the metrics and the published CloudEvents equal to the model.
func TestProductServiceModelProp(t *testing.T) {
	runSvcModel(t, nil)
}

// TestProductServiceModelPropCoverage: the generator reaches every use-case outcome (refusals,
// no-ops, retries, supersedes, the cross-SKU GTIN refusal) and every level active and retired.
// Three rapid.Check runs are pooled into one count, so a rare outcome is not a coin toss at the
// default 100 checks.
func TestProductServiceModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runSvcModel(t, cov)
	}
	for _, label := range svcRequired {
		cov.declare(label)
	}
	t.Logf("outcomes %v", cov.actions)
	cov.require(t, "active:EACH", "active:INNER", "active:CASE", "active:PALLET", "retired:EACH", "retired:CASE", "classified", "measured", "pack:measured", "two-skus")
}

var svcRequired = []string{
	"register:created", "register:changed", "register:unchanged", "register:invalid-sku", "register:invalid-description",
	"classify:created", "classify:replaced", "classify:noop", "classify:invalid", "classify:not-found",
	"dims:ok", "dims:noop", "dims:invalid", "dims:not-found",
	"measure:ok", "measure:noop", "measure:stale", "measure:future", "measure:invalid", "measure:not-found",
	"declare:new", "declare:supersede", "declare:noop", "declare:other-sku", "declare:assigned", "declare:immutable",
	"declare:order", "declare:shape", "declare:invalid-input", "declare:not-found",
	"retire:ok", "retire:in-use", "retire:noop", "retire:none", "retire:invalid-reason", "retire:invalid-level", "retire:not-found",
	"packmeasure:ok", "packmeasure:noop", "packmeasure:stale", "packmeasure:below", "packmeasure:none", "packmeasure:invalid", "packmeasure:not-found",
	"retry:sent",
}

func (h *svcHarness) states() []string {
	var out []string
	for _, l := range h.m.levels {
		state := "retired:"
		if l.active {
			state = "active:"
		}
		out = append(out, state+l.level)
		if l.reading != nil {
			out = append(out, "pack:measured")
		}
	}
	for _, p := range h.m.products {
		if p.tags != nil {
			out = append(out, "classified")
		}
		if p.reading != nil {
			out = append(out, "measured")
		}
	}
	if len(h.m.products) == 2 {
		out = append(out, "two-skus")
	}
	return out
}

// svcText is the documented text rule (at most n runes, no control character, empty allowed).
func svcText(s string, n int) bool {
	return len([]rune(s)) <= n && !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r < 0xa0) })
}

func svcValidDims(d usecases.DimensionsInput) error {
	for _, v := range []int64{d.LengthMm, d.WidthMm, d.HeightMm} {
		if v < 1 || v > 20000 {
			return product.ErrInvalidDimension
		}
	}
	if d.WeightG < 1 || d.WeightG > 2000000 {
		return product.ErrInvalidWeight
	}
	return nil
}
