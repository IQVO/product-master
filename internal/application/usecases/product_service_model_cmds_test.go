package usecases_test

import (
	"slices"
	"strings"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/product-master/internal/application/ports"
	"github.com/claudioed/product-master/internal/application/repository"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// The commands of the product service model (product_service_model_prop_test.go). Every action
// stores itself in h.last, so `retry` re-sends exactly the previous command; the prediction runs
// at call time, from the state the first send left.

func (h *svcHarness) register(t *rapid.T) {
	sku := rapid.SampledFrom([]string{"SKU-A", "SKU-B", "bad sku"}).Draw(t, "registerSKU")
	desc := rapid.SampledFrom([]string{"battery", "cable", "", strings.Repeat("x", product.MaxDescriptionLength+1)}).Draw(t, "description")
	h.last = func(t *rapid.T) { h.registerOne(t, sku, desc) }
	h.registerOne(t, sku, desc)
}

func (h *svcHarness) registerOne(t *rapid.T, sku, desc string) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, events, want := next.predictRegister(sku, desc)
	res, err := (&usecases.RegisterProduct{Writer: h.w, Metrics: h.metrics}).Handle(h.ctx, usecases.RegisterProductCommand{SKU: sku, Description: desc})
	if want == nil && (res.Created != (label == "register:created") || res.Product.Version() != next.products[sku].version || res.Product.Description() != desc) {
		t.Fatalf("%s: created=%v v%d %q, model v%d", label, res.Created, res.Product.Version(), res.Product.Description(), next.products[sku].version)
	}
	h.expect(t, label, before, err, want, events, next)
}

func (m *svcModel) predictRegister(sku, desc string) (string, []svcEvent, error) {
	p, ok := m.products[sku]
	switch {
	case sku == "bad sku":
		return "register:invalid-sku", nil, product.ErrInvalidSKU
	case !svcText(desc, product.MaxDescriptionLength):
		return "register:invalid-description", nil, product.ErrInvalidDescription
	case !ok:
		m.products[sku] = &svcProduct{version: 1, desc: desc}
		m.metrics = append(m.metrics, ports.ProductRegistrationOutcomeCreated)
		return "register:created", []svcEvent{{name: "ProductRegistered", sku: sku, version: 1, data: map[string]any{"description": desc}}}, nil
	case p.desc == desc:
		m.metrics = append(m.metrics, ports.ProductRegistrationOutcomeUnchanged)
		return "register:unchanged", nil, nil
	}
	p.desc = desc
	p.version++
	m.metrics = append(m.metrics, ports.ProductRegistrationOutcomeDescriptionChanged)
	return "register:changed", []svcEvent{{name: "ProductDescriptionChanged", sku: sku, version: p.version, data: map[string]any{"description": desc}}}, nil
}

func (h *svcHarness) classify(t *rapid.T) {
	sku := svcDrawSKU(t)
	tags := rapid.SampledFrom(svcTags).Draw(t, "tags")
	h.last = func(t *rapid.T) { h.classifyOne(t, sku, tags) }
	h.classifyOne(t, sku, tags)
}

func (h *svcHarness) classifyOne(t *rapid.T, sku string, tags []string) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, events, want := next.predictClassify(sku, tags)
	res, err := (&usecases.ClassifyProduct{Writer: h.w}).Handle(h.ctx, usecases.ClassifyProductCommand{SKU: sku, HandlingTags: tags})
	if want == nil && (res.Created != (label == "classify:created") || res.Product.Version() != next.products[sku].version) {
		t.Fatalf("%s: created=%v v%d, model v%d", label, res.Created, res.Product.Version(), next.products[sku].version)
	}
	h.expect(t, label, before, err, want, events, next)
}

// svcTagError is the closed-set rule: at least one tag, each a known tag, none twice.
func svcTagError(tags []string) error {
	if len(tags) == 0 {
		return product.ErrNoHandlingTags
	}
	seen := map[string]bool{}
	for _, tag := range tags {
		if !slices.Contains([]string{"Hazmat", "Fragile", "TemperatureSensitive", "Oversized", "HighValue"}, tag) {
			return product.ErrUnknownHandlingTag
		}
		if seen[tag] {
			return product.ErrDuplicateHandlingTag
		}
		seen[tag] = true
	}
	return nil
}

func (m *svcModel) predictClassify(sku string, tags []string) (string, []svcEvent, error) {
	sorted := slices.Sorted(slices.Values(tags))
	p, ok := m.products[sku]
	switch err := svcTagError(tags); {
	case sku == "bad sku":
		return "classify:invalid", nil, product.ErrInvalidSKU
	case err != nil:
		return "classify:invalid", nil, err
	case !ok:
		return "classify:not-found", nil, repository.ErrProductNotFound
	case slices.Equal(p.tags, sorted):
		return "classify:noop", nil, nil
	}
	label := "classify:replaced"
	if p.tags == nil {
		label = "classify:created"
	}
	p.tags = sorted
	p.version++
	return label, []svcEvent{{name: "ProductClassified", sku: sku, version: p.version, data: map[string]any{"classification_source": "native"}}}, nil
}

func (h *svcHarness) declareDims(t *rapid.T) {
	sku := svcDrawSKU(t)
	d := rapid.SampledFrom(svcDims).Draw(t, "dims")
	h.last = func(t *rapid.T) { h.declareDimsOne(t, sku, d) }
	h.declareDimsOne(t, sku, d)
}

func (h *svcHarness) declareDimsOne(t *rapid.T, sku string, d usecases.DimensionsInput) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, events, want := next.predictDims(sku, d)
	p, err := (&usecases.DeclareDimensions{Writer: h.w}).Handle(h.ctx, usecases.DeclareDimensionsCommand{SKU: sku, DimensionsInput: d})
	h.checkVersion(t, label, p, want, next, sku)
	h.expect(t, label, before, err, want, events, next)
}

func (h *svcHarness) checkVersion(t *rapid.T, label string, p *product.Product, want error, next svcModel, sku string) {
	if want == nil && (p == nil || p.Version() != next.products[sku].version) {
		t.Fatalf("%s: answered %v, model v%d", label, p, next.products[sku].version)
	}
	if want != nil && p != nil {
		t.Fatalf("%s: a refusal answered a product", label)
	}
}

func (m *svcModel) predictDims(sku string, d usecases.DimensionsInput) (string, []svcEvent, error) {
	p, ok := m.products[sku]
	switch err := svcValidDims(d); {
	case sku == "bad sku":
		return "dims:invalid", nil, product.ErrInvalidSKU
	case err != nil:
		return "dims:invalid", nil, err
	case !ok:
		return "dims:not-found", nil, repository.ErrProductNotFound
	case p.declared != nil && *p.declared == d:
		return "dims:noop", nil, nil
	}
	p.declared = &d
	p.version++
	source := "declared"
	if p.reading != nil {
		source = "measured"
	}
	return "dims:ok", []svcEvent{{name: "ProductDimensionsDeclared", sku: sku, version: p.version, data: map[string]any{"effective_source": source}}}, nil
}

func (h *svcHarness) measure(t *rapid.T) {
	sku := svcDrawSKU(t)
	d := rapid.SampledFrom(svcDims).Draw(t, "measuredDims")
	at := h.drawAt(t, h.m.reading(sku, ""))
	device := rapid.SampledFrom([]string{"", "scale-1"}).Draw(t, "device")
	h.last = func(t *rapid.T) { h.measureOne(t, sku, d, at, device) }
	h.measureOne(t, sku, d, at, device)
}

// reading is the current measurement of the product (level "") or of its active level.
func (m svcModel) reading(sku, level string) *svcReading {
	if level == "" {
		if p, ok := m.products[sku]; ok {
			return p.reading
		}
		return nil
	}
	if l := m.active(sku, level); l != nil {
		return l.reading
	}
	return nil
}

// drawAt is a measurement time: in the future, now, earlier, or (when there is a reading) the
// current reading's time or just before it.
func (h *svcHarness) drawAt(t *rapid.T, cur *svcReading) time.Time {
	if cur != nil {
		switch rapid.IntRange(0, 3).Draw(t, "atCurrent") {
		case 0:
			return cur.at
		case 1:
			return cur.at.Add(-time.Minute)
		}
	}
	return h.clock.now.Add(-rapid.SampledFrom(svcAges).Draw(t, "age"))
}

func (h *svcHarness) measureOne(t *rapid.T, sku string, d usecases.DimensionsInput, at time.Time, device string) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, events, want := next.predictMeasure(sku, d, at, device, h.clock.now)
	p, err := (&usecases.RecordMeasurement{Writer: h.w}).Handle(h.ctx, usecases.RecordMeasurementCommand{SKU: sku, DimensionsInput: d, MeasuredAt: at, DeviceID: device})
	h.checkVersion(t, label, p, want, next, sku)
	h.expect(t, label, before, err, want, events, next)
}

func (m *svcModel) predictMeasure(sku string, d usecases.DimensionsInput, at time.Time, device string, now time.Time) (string, []svcEvent, error) {
	p, ok := m.products[sku]
	switch err := svcValidDims(d); {
	case sku == "bad sku":
		return "measure:invalid", nil, product.ErrInvalidSKU
	case err != nil:
		return "measure:invalid", nil, err
	case at.After(now):
		return "measure:future", nil, product.ErrMeasuredAtInFuture
	case !ok:
		return "measure:not-found", nil, repository.ErrProductNotFound
	case p.reading != nil && at.Before(p.reading.at):
		return "measure:stale", nil, product.ErrStaleMeasurement
	case p.reading != nil && *p.reading == (svcReading{at: at, dims: d, device: device}):
		return "measure:noop", nil, nil
	}
	p.reading = &svcReading{at: at, dims: d, device: device}
	p.version++
	return "measure:ok", []svcEvent{{name: "ProductMeasured", sku: sku, version: p.version, data: map[string]any{"effective_source": "measured"}}}, nil
}

func (h *svcHarness) retire(t *rapid.T) {
	sku := svcDrawSKU(t)
	level := rapid.SampledFrom(append(slices.Clone(svcLevels), "BOX")).Draw(t, "retireLevel")
	if len(h.m.levels) > 0 && rapid.IntRange(0, 2).Draw(t, "retireKnown") == 0 {
		l := rapid.SampledFrom(h.m.levels).Draw(t, "retireOf")
		sku, level = l.sku, l.level
	}
	reason := rapid.SampledFrom([]string{"", "discontinued", strings.Repeat("r", product.MaxReasonChars+1)}).Draw(t, "reason")
	h.last = func(t *rapid.T) { h.retireOne(t, sku, level, reason) }
	h.retireOne(t, sku, level, reason)
}

func (h *svcHarness) retireOne(t *rapid.T, sku, level, reason string) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, events, want := next.predictRetire(sku, level, reason)
	p, err := (&usecases.RetirePackLevel{Writer: h.w}).Handle(h.ctx, usecases.RetirePackLevelCommand{SKU: sku, Level: level, Reason: reason})
	h.checkVersion(t, label, p, want, next, sku)
	h.expect(t, label, before, err, want, events, next)
}

func (m *svcModel) predictRetire(sku, level, reason string) (string, []svcEvent, error) {
	p, ok := m.products[sku]
	if reason == "" {
		reason = "retired"
	}
	switch {
	case sku == "bad sku":
		return "retire:invalid-level", nil, product.ErrInvalidSKU
	case svcRank[level] == 0:
		return "retire:invalid-level", nil, product.ErrInvalidPackLevel
	case !ok:
		return "retire:not-found", nil, repository.ErrProductNotFound
	case !svcText(reason, product.MaxReasonChars):
		return "retire:invalid-reason", nil, product.ErrInvalidReason
	}
	if l := m.active(sku, level); l != nil {
		if slices.ContainsFunc(m.levels, func(p *svcLevel) bool { return p.sku == sku && p.active && p.child == l.gtin }) {
			return "retire:in-use", nil, product.ErrPackLevelInUse // ADR 0017: an active parent names it; top-down only
		}
		l.active = false
		p.version++
		return "retire:ok", []svcEvent{{name: "ProductPackLevelRetired", sku: sku, version: p.version, data: map[string]any{"reason": reason, "level": level, "gtin": l.gtin}}}, nil
	}
	if slices.ContainsFunc(m.levels, func(l *svcLevel) bool { return l.sku == sku && l.level == level }) {
		return "retire:noop", nil, nil
	}
	return "retire:none", nil, product.ErrPackLevelNotFound
}

func (h *svcHarness) measurePack(t *rapid.T) {
	sku := svcDrawSKU(t)
	level := rapid.SampledFrom(append(slices.Clone(svcLevels), "BOX")).Draw(t, "measureLevel")
	var measured []*svcLevel
	for _, l := range h.m.levels {
		if l.active && l.reading != nil {
			measured = append(measured, l)
		}
	}
	d := rapid.SampledFrom(svcDims).Draw(t, "packDims")
	at := h.drawAt(t, h.m.reading(sku, level))
	if len(measured) > 0 && rapid.Bool().Draw(t, "remeasure") {
		// a valid reading of an already measured level: the same one, an older one, or a newer one
		l := rapid.SampledFrom(measured).Draw(t, "measuredLevel")
		sku, level, d = l.sku, l.level, rapid.SampledFrom(svcDims[:4]).Draw(t, "remeasureDims")
		switch rapid.IntRange(0, 2).Draw(t, "remeasureKind") {
		case 0:
			d, at = l.reading.dims, l.reading.at
		case 1:
			at = l.reading.at.Add(-time.Minute)
		default:
			at = h.clock.now
		}
	}
	h.last = func(t *rapid.T) { h.measurePackOne(t, sku, level, d, at) }
	h.measurePackOne(t, sku, level, d, at)
}

func (h *svcHarness) measurePackOne(t *rapid.T, sku, level string, d usecases.DimensionsInput, at time.Time) {
	h.tick(t)
	before := len(h.ob.Messages())
	next := h.m.clone()
	label, events, want := next.predictMeasurePack(sku, level, d, at, h.clock.now)
	p, err := (&usecases.RecordPackLevelMeasurement{Writer: h.w}).Handle(h.ctx, usecases.RecordPackLevelMeasurementCommand{SKU: sku, Level: level, DimensionsInput: d, MeasuredAt: at})
	h.checkVersion(t, label, p, want, next, sku)
	h.expect(t, label, before, err, want, events, next)
}

func (m *svcModel) predictMeasurePack(sku, level string, d usecases.DimensionsInput, at, now time.Time) (string, []svcEvent, error) {
	p, ok := m.products[sku]
	switch err := svcValidDims(d); {
	case sku == "bad sku":
		return "packmeasure:invalid", nil, product.ErrInvalidSKU
	case svcRank[level] == 0:
		return "packmeasure:invalid", nil, product.ErrInvalidPackLevel
	case err != nil:
		return "packmeasure:invalid", nil, err
	case at.After(now):
		return "packmeasure:invalid", nil, product.ErrMeasuredAtInFuture
	case !ok:
		return "packmeasure:not-found", nil, repository.ErrProductNotFound
	}
	l := m.active(sku, level)
	switch {
	case l == nil:
		return "packmeasure:none", nil, product.ErrPackLevelNotFound
	case l.reading != nil && at.Before(l.reading.at):
		return "packmeasure:stale", nil, product.ErrStaleMeasurement
	case l.reading != nil && *l.reading == (svcReading{at: at, dims: d}):
		return "packmeasure:noop", nil, nil
	case m.below(sku, l.child, l.qty, d.WeightG):
		return "packmeasure:below", nil, product.ErrPackDimensionsBelowContents
	}
	l.reading = &svcReading{at: at, dims: d}
	p.version++
	return "packmeasure:ok", []svcEvent{{name: "ProductPackLevelMeasured", sku: sku, version: p.version, data: map[string]any{"level": level, "gtin": l.gtin}}}, nil
}

// below is the contents rule: weight under qty x the child's known weight (its measurement, else,
// for an EACH child, the product's measured then declared unit weight).
func (m svcModel) below(sku, child string, qty int, weight int64) bool {
	c := m.byGTIN(child)
	if c == nil {
		return false
	}
	var known int64
	p := m.products[sku]
	switch {
	case c.reading != nil:
		known = c.reading.dims.WeightG
	case c.level != "EACH":
		return false
	case p.reading != nil:
		known = p.reading.dims.WeightG
	case p.declared != nil:
		known = p.declared.WeightG
	}
	return weight < int64(qty)*known
}
