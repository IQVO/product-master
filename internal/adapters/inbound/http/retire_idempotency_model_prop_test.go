package http_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pgregory.net/rapid"

	inboundhttp "github.com/claudioed/product-master/internal/adapters/inbound/http"
	"github.com/claudioed/product-master/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/product-master/internal/adapters/outbound/kafka"
	"github.com/claudioed/product-master/internal/adapters/outbound/memory"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/shared/gs1"
)

// The router-level model of the one Idempotency-Key route, POST
// /products/{sku}/pack-levels/{level}/retirements (ADR 0015), driven through the real router over
// the memory repository, outbox, unit of work and idempotency store with the real encoder. The model
// keeps the active levels, the level history, the outbox row count and every key it predicts the
// store keeps: a 2xx and a FINAL refusal (400) are stored, a RETRYABLE one (404, 409
// pack-level-in-use) is not. Retiring the EACH an active CASE names is refused (ADR 0017); `topDown`
// retires the CASE and re-sends the refused request under its own key, which then retires the EACH. A `retry`
// re-sends the previous request with the same key and body: a stored answer comes back
// byte-identical with Idempotency-Replayed: true and no new outbox row; an unstored one re-executes.
// `reuse` sends the previous key with another request on the same route: 409 idempotency-key-reused
// when that key is stored, a normal execution otherwise. `declare` re-activates levels (PUT, no key).

var rtGTINs = []string{rtGTIN("400638133393"), rtGTIN("590123412345"), rtGTIN("2400638133393"), rtGTIN("3400638133393"), rtGTIN("5400638133393"), rtGTIN("6400638133393")}

func rtGTIN(payload string) string {
	g, err := gs1.NewGTIN(payload)
	if err != nil {
		panic(err)
	}
	return g.String()
}

type rtRequest struct{ key, path, body string }

type rtStored struct {
	req    rtRequest
	status int
	body   string
}

type rtHarness struct {
	router  http.Handler
	ob      *memory.OutboxRepo
	store   *memory.IdempotencyStore
	active  map[string]string // level -> GTIN
	child   string            // the GTIN the active CASE names as its child (ADR 0017)
	refused *rtRequest        // the last request refused pack-level-in-use (topDown clears it)
	history map[string]bool
	used    map[string]bool // GTINs ever declared
	stored  map[string]rtStored
	rows    int
	keys    int
	last    *rtRequest
	cov     *modelCoverage
}

func newRTHarness(t *rapid.T, cov *modelCoverage) *rtHarness {
	products, ob := memory.NewProductRepo(), memory.NewOutboxRepo()
	w := usecases.Writer{Products: products, Outbox: ob, Encoder: kafka.NewEncoder(), UoW: memory.NewUnitOfWork(products, ob), Clock: fixedClock{}}
	store := memory.NewIdempotencyStore()
	s := &inboundhttp.Server{
		RegisterProduct: &usecases.RegisterProduct{Writer: w}, DeclarePackLevel: &usecases.DeclarePackLevel{Writer: w},
		RetirePackLevel: &usecases.RetirePackLevel{Writer: w}, GetProduct: &usecases.GetProduct{Products: products},
		Idempotency: store, Readiness: &inboundhttp.Readiness{},
	}
	h := &rtHarness{router: inboundhttp.NewRouter(s), ob: ob, store: store, active: map[string]string{}, history: map[string]bool{}, used: map[string]bool{}, stored: map[string]rtStored{}, cov: cov}
	if rec := h.serve(http.MethodPut, "/products/SKU-1", `{"description":"battery"}`, ""); rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	h.rows = 1
	return h
}

func (h *rtHarness) serve(method, path, body, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	h.router.ServeHTTP(rec, req)
	return rec
}

// declare PUTs a fresh GTIN at EACH or CASE (CASE over the active EACH).
func (h *rtHarness) declare(t *rapid.T) {
	level := rapid.SampledFrom([]string{"EACH", "CASE"}).Draw(t, "declareLevel")
	var gtin string
	for _, g := range rtGTINs {
		if !h.used[g] {
			gtin = g
			break
		}
	}
	child, hasChild := h.active["EACH"]
	if gtin == "" || (level == "CASE" && !hasChild) {
		return
	}
	body := fmt.Sprintf(`{"gtin":%q}`, gtin)
	if level == "CASE" {
		body = fmt.Sprintf(`{"gtin":%q,"childGtin":%q,"qtyOfChild":2}`, gtin, child)
	}
	rec := h.serve(http.MethodPut, "/products/SKU-1/pack-levels/"+level, body, "")
	want, rows := http.StatusCreated, 1
	if h.history[level] {
		want = http.StatusOK
	}
	if _, ok := h.active[level]; ok {
		rows = 2 // the old GTIN is superseded
	}
	if rec.Code != want {
		t.Fatalf("declare %s = %d %s, want %d", level, rec.Code, rec.Body, want)
	}
	h.used[gtin], h.active[level], h.history[level] = true, gtin, true
	if level == "CASE" {
		h.child = child
	}
	h.rows += rows
	h.cov.ran("declare")
	h.check(t)
}

func (h *rtHarness) drawRetire(t *rapid.T) rtRequest {
	sku := rapid.SampledFrom([]string{"SKU-1", "SKU-1", "SKU-1", "SKU-9"}).Draw(t, "sku")
	level := rapid.SampledFrom([]string{"EACH", "CASE", "CASE", "INNER", "BOX"}).Draw(t, "level")
	body := rapid.SampledFrom([]string{"", `{"reason":"discontinued"}`, `{"reason":"` + strings.Repeat("r", 201) + `"}`}).Draw(t, "body")
	return rtRequest{path: "/products/" + sku + "/pack-levels/" + level + "/retirements", body: body}
}

func (h *rtHarness) retire(t *rapid.T) {
	req := h.drawRetire(t)
	h.keys++
	req.key = fmt.Sprintf("rt-%d", h.keys)
	h.send(t, req)
}

func (h *rtHarness) retry(t *rapid.T) {
	if h.last == nil {
		return
	}
	h.send(t, *h.last)
}

func (h *rtHarness) reuse(t *rapid.T) {
	if h.last == nil {
		return
	}
	req := h.drawRetire(t)
	req.key = h.last.key
	h.send(t, req)
}

// topDown clears the last pack-level-in-use refusal the operator's way: retire the CASE (a new
// key), then send the refused request again under ITS key. The refusal was not stored, so the
// model predicts a fresh execution that retires the EACH (when the key has not been stored since
// by a `reuse`, and the EACH is still the CASE's child).
func (h *rtHarness) topDown(t *rapid.T) {
	if h.refused == nil {
		return
	}
	refused := *h.refused
	h.refused = nil
	h.keys++
	h.send(t, rtRequest{key: fmt.Sprintf("rt-%d", h.keys), path: "/products/SKU-1/pack-levels/CASE/retirements"})
	_, stored := h.stored[refused.key]
	_, eachActive := h.active["EACH"]
	h.send(t, refused)
	if !stored && eachActive {
		if _, still := h.active["EACH"]; !still {
			h.cov.ran("retry:in-use-cleared")
		}
	}
}

// predictFresh is what a first execution answers: status, reason of the Retired event ("" = none),
// and whether the store keeps the answer.
func (h *rtHarness) predictFresh(req rtRequest) (string, int, string, bool) {
	parts := strings.Split(req.path, "/")
	sku, level := parts[2], parts[4]
	reason := "retired"
	if req.body != "" {
		var b struct{ Reason string }
		_ = json.Unmarshal([]byte(req.body), &b)
		reason = b.Reason
	}
	_, active := h.active[level]
	_, caseActive := h.active["CASE"]
	switch {
	case level == "BOX":
		return "invalid-level", http.StatusBadRequest, "", true
	case sku != "SKU-1":
		return "product-not-found", http.StatusNotFound, "", false
	case len(reason) > 200:
		return "invalid-reason", http.StatusBadRequest, "", true
	case active && level == "EACH" && caseActive && h.child == h.active["EACH"]:
		return "in-use", http.StatusConflict, "", false // RETRYABLE (ADR 0015, 0017): not stored
	case active:
		return "retired", http.StatusOK, reason, true
	case h.history[level]:
		return "already-retired", http.StatusOK, "", true
	}
	return "level-not-found", http.StatusNotFound, "", false
}

func (h *rtHarness) send(t *rapid.T, req rtRequest) {
	rerun := h.last != nil && *h.last == req
	h.last = &req
	rec := h.serve(http.MethodPost, req.path, req.body, req.key)
	replayed := rec.Header().Get("Idempotency-Replayed")
	if st, ok := h.stored[req.key]; ok {
		h.checkStored(t, req, st, rec)
		return
	}
	label, status, reason, stored := h.predictFresh(req)
	h.cov.ran("fresh:" + label)
	if rerun {
		h.cov.ran("retry:re-executed")
	}
	if rec.Code != status || replayed != "" {
		t.Fatalf("%v: %d %q %s, want %d (%s)", req, rec.Code, replayed, rec.Body, status, label)
	}
	if reason != "" {
		level := strings.Split(req.path, "/")[4]
		h.checkRetired(t, level, reason)
		delete(h.active, level)
		h.rows++
	}
	if stored {
		h.stored[req.key] = rtStored{req: req, status: rec.Code, body: rec.Body.String()}
	}
	if label == "in-use" {
		h.refused = &req
	}
	h.check(t)
}

// checkStored: a stored key answers its first answer again for the same request, 409 for another.
func (h *rtHarness) checkStored(t *rapid.T, req rtRequest, st rtStored, rec *httptest.ResponseRecorder) {
	replayed := rec.Header().Get("Idempotency-Replayed")
	switch {
	case st.req != req:
		h.cov.ran("reuse:409")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "idempotency-key-reused") || replayed != "" {
			t.Fatalf("reused key %s: %d %q %s", req.key, rec.Code, replayed, rec.Body)
		}
	default:
		h.cov.ran("replay:" + fmt.Sprint(st.status))
		if rec.Code != st.status || rec.Body.String() != st.body || replayed != "true" {
			t.Fatalf("replay of %v: %d %q %s, want %d true %s", req, rec.Code, replayed, rec.Body, st.status, st.body)
		}
	}
	h.check(t)
}

// checkRetired decodes the newest outbox row: the CloudEvent of this retirement.
func (h *rtHarness) checkRetired(t *rapid.T, level, reason string) {
	msgs := h.ob.Messages()
	if len(msgs) != h.rows+1 {
		t.Fatalf("outbox has %d rows, model %d", len(msgs), h.rows+1)
	}
	e, err := cloudevents.Decode(msgs[len(msgs)-1].Value)
	if err != nil || e.Type() != "com.warehouse.wms.product-master.product.ProductPackLevelRetired" || e.Subject() != "SKU-1" {
		t.Fatalf("retired row: %v %v", e, err)
	}
	var data map[string]any
	if err := json.Unmarshal(e.Data(), &data); err != nil || data["level"] != level || data["reason"] != reason || data["gtin"] != h.active[level] {
		t.Fatalf("retired data %v (%v), want %s %s %s", data, err, level, reason, h.active[level])
	}
}

// check: the outbox and the store hold exactly what the model says.
func (h *rtHarness) check(t *rapid.T) {
	if n := len(h.ob.Messages()); n != h.rows {
		t.Fatalf("outbox has %d rows, model %d", n, h.rows)
	}
	if n := h.store.Len(); n != len(h.stored) {
		t.Fatalf("store keeps %d keys, model %d", n, len(h.stored))
	}
}

func (h *rtHarness) states() []string {
	var out []string
	for level := range h.history {
		if _, ok := h.active[level]; !ok {
			out = append(out, "retired:"+level)
		}
	}
	return out
}

func runRetireModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newRTHarness(t, cov)
		cov.repeat(t, map[string]func(*rapid.T){"declare": h.declare, "retire": h.retire, "retry": h.retry, "reuse": h.reuse, "topDown": h.topDown}, h.check, h.states)
	})
}

// TestRetireIdempotencyModelProp: random retirements, retries with the same key and re-used keys
// keep the answers, the outbox and the idempotency store equal to the model.
func TestRetireIdempotencyModelProp(t *testing.T) {
	runRetireModel(t, nil)
}

// TestRetireIdempotencyModelPropCoverage: every first-execution outcome, a replay of a stored 200
// and 400, a re-executed 404 and 409 pack-level-in-use, a 409 reuse and a refused retirement that
// the same key completes after the parent is retired all happen at rapid's default 100 checks.
func TestRetireIdempotencyModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runRetireModel(t, cov)
	for _, label := range []string{"fresh:invalid-level", "fresh:product-not-found", "fresh:invalid-reason", "fresh:retired", "fresh:already-retired", "fresh:level-not-found", "fresh:in-use", "replay:200", "replay:400", "reuse:409", "retry:re-executed", "retry:in-use-cleared"} {
		cov.declare(label)
	}
	t.Logf("outcomes %v", cov.actions)
	cov.require(t, "retired:EACH", "retired:CASE")
}
