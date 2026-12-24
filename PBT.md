# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzDecodeJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzDecodeOptionalJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeOptionalJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzAnalyticsConsumerEventData` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerEventData: a well-formed CloudEvent envelope around ANY data payload and subject never panics the consumer and never makes it return an error. |
| `FuzzAnalyticsConsumerRawMessage` | `internal/adapters/inbound/kafka` | FuzzAnalyticsConsumerRawMessage: any bytes on the topic never panic the consumer and never make it return an error (a non-CloudEvent is logged and skipped). |
| `FuzzParseScan` | `internal/domain/shared/gs1` | FuzzParseScan: whatever a scanner (or an attacker) sends, the parser must not panic, and a successful parse must satisfy the structural rules the callers rely on. |
| `FuzzNewSKU` | `internal/domain/product` | FuzzNewSKU: any string is either a SKU of 1..64 runes without whitespace, control characters or '/' that reads back unchanged, or ErrInvalidSKU. |
| `FuzzParseGTIN` | `internal/domain/product` | FuzzParseGTIN: any string either parses to a 14-digit GTIN that is not variable measure and parses back to itself, or is refused with ErrInvalidGTIN or ErrVariableMeasureUnsupported. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestIdempotencyKeyShapeProp` | `internal/adapters/inbound/http` | TestIdempotencyKeyShapeProp: 1..128 printable ASCII characters are valid; an empty key, one longer than 128, or any key holding a control, DEL or non-ASCII character is not. |
| `TestRetireIdempotencyModelProp` (+ `...Coverage`) | `internal/adapters/inbound/http` | Router-level model of the one Idempotency-Key route (POST retirements): first answers, byte-identical replays with `Idempotency-Replayed: true`, re-executed RETRYABLE 404s, 409 on a re-used key, outbox rows and stored keys equal the model. |
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestProductServiceModelProp` (+ `...Coverage`) | `internal/application/usecases` | Model of every write use case plus ResolveGTIN/GetProduct over the memory adapters and the real encoder: answers, refusals, repository state, registration metrics and every outbox row decoded as a CloudEvent (type, source, subject, data version and fields) equal the model; `retry` re-sends the previous command. |
| `TestProductModelProp` (+ `...Coverage`) | `internal/domain/product` | Model of the Product aggregate: every command, legal and illegal, emits exactly the predicted events and keeps every getter (and a product rehydrated from them) equal to the model. Replaces wave 1's `TestProductChangesAreIdempotentAndVersionedProp`. |
| `TestClassificationIsASetProp` | `internal/domain/product` | Tag order never matters, Tags() is the stable order, Equal is an equivalence matching "same tags and classes", rehydration round-trips. |
| `TestDiscrepancyMatchesARationalOracleProp` | `internal/domain/product` | Discrepancy equals an exact big.Rat oracle (|m-d|/d > 1/10 on volume or weight), around the 10 % boundary and at the bounds. |
| `TestPackLevelBelowIsAStrictOrderProp` | `internal/domain/product` | Below is a strict total order on EACH < INNER < CASE < PALLET, unknown levels are below and above nothing, ParsePackLevel accepts exactly the four names. |

## Model-based coverage

Classes per the fleet standard (A stateful aggregate, B pure policy / value object, C projection, D decoder, E nothing to test).

| Package | Class | Test |
|---|---|---|
| `internal/domain/product` (Product aggregate) | A | `TestProductModelProp` + `TestProductModelPropCoverage` (new; wave 1's 3-command model covered no classification, no pack levels, no illegal commands, no event payloads and had no coverage twin) |
| `internal/domain/product` (SKU, Classification, UnitDimensions/Measurement, PhysicalProfile, PackLevel, ParseGTIN) | B / D | `TestClassificationIsASetProp`, `TestDiscrepancyMatchesARationalOracleProp`, `TestPackLevelBelowIsAStrictOrderProp`, `FuzzNewSKU`, `FuzzParseGTIN` |
| `internal/domain/shared/gs1` | B / D | Wave 1 `FuzzParseScan` + example tests (156 mutants, 100 %). The package is byte-identical to the harness template (a test enforces it), so no test is added inside it. |
| `internal/application/usecases` (the product service) | A (application) | `TestProductServiceModelProp` + `TestProductServiceModelPropCoverage` |
| `internal/adapters/inbound/http` (Idempotency-Key middleware on POST retirements) | A (adapter) | `TestRetireIdempotencyModelProp` + `TestRetireIdempotencyModelPropCoverage` |

How the model tests are built:
- Product aggregate: a model of plain values (description, classification and source, declared dimensions, latest
  reading, pack levels in declaration order with their own child/quantity/units/reading/effective dates). Every command
  has an action that draws legal AND illegal inputs (invalid level/GTIN/variable-measure GTIN, out-of-range quantities
  incl. `MaxPackQuantity` and `+1`, wrong units, missing/foreign/higher child, a held GTIN at another level or retired,
  changed content quantity, weights at `need-1/need/need+1` of the contents rule, stale/identical/corrected
  measurements, invalid reasons). Refusals are `errors.Is` + no event + unchanged getters; accepted commands compare the
  returned events with `reflect.DeepEqual` against events built from the model (version, UTC time, payload, the
  `superseded` retirement before the new declaration). The invariant compares a getter view (incl. Active/ByGTIN for
  every pool GTIN, Effective, EffectiveSource, Discrepancy) and rebuilds the product through `Rehydrate*` (the
  repository path). After each DeclarePackLevel the caller's `Dims` is overwritten to prove the aggregate kept a copy.
  The generator draws the next VALID pack-level step and injects at most one fault (a third of the draws), plus an
  `advance` action that runs the real next legal declaration, so EACH..PALLET, supersedes and retirements of every level
  are reached at the default 100 checks. Some runs start from a rehydrated legacy-import classification so
  "confirming a legacy classification is a change" is exercised. Runs use `t.Repeat`.
- Product service: the model keeps per-SKU state and the pack levels of both SKUs (the cross-SKU GTIN rule is the use
  case's own invariant). `retry` re-sends the previous command (closure), predicted at call time; the write routes are
  PUTs, so their idempotency is "same command again = same product, no second event, unchanged registration outcome".
  Each new outbox row is decoded with `cloudevents.Decode`. The coverage twin pools three `rapid.Check` runs.
- Idempotency-Key: driven through the real router with `httptest.NewRecorder`; the model predicts which answers are
  stored (2xx and FINAL 400s) and which are not (RETRYABLE 404s), and checks `IdempotencyStore.Len()` after every
  request.

Each coverage twin asserts every action and every outcome label ran and every listed state was reached; verified with
`go test -run Coverage -count=200` per package (0 failures). Hand mutations (inverted or removed guards, `<` vs `<=`
on the contents and 10 % rules, alias instead of copy, UTC dropped, default reason, cross-SKU check, Created flags,
validation-before-load, stored-refusal and replay-header and fingerprint in the middleware; 28 in total) all failed
the matching property and shrank (`product-master-handmut.py` in the wave scratch dir).

## Not covered, and why

- MCP (`cmd/mcp`) and A2A tool arguments beyond `decodeStrict`: decoded by the SDK into the same use-case commands the
  service model covers; no separate fuzz target yet.
- Projector replay (analytics store) and database-backed behaviour: integration tests (testcontainers) cover them.

## Findings

- decodeJSON, decodeOptionalJSON and the A2A decodeStrict accepted a body with a stray closing bracket (`{}}`); fixed, seeds in the fuzz targets.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.

- Wave 2 (model-based tests): no defect found in the Product aggregate, the use cases or the Idempotency-Key
  middleware; every predicted answer, event and stored key matched.

## Observations

- Resolved (owner decision 2026-12-19, ADR 0017): RetirePackLevel used to retire a level even while a higher ACTIVE
  level named it as its child (retiring EACH left an active CASE over a retired EACH). It now refuses with
  ErrPackLevelInUse (REST 409 `pack-level-in-use`, RETRYABLE per ADR 0015: not stored, the same key retries once the
  parent is retired); retirement is top-down only, never a cascade. The models predict the refusal: `retire:in-use` in
  TestProductModelProp and TestProductServiceModelProp, `fresh:in-use` and `retry:in-use-cleared` (the same key retires
  the EACH after the CASE is retired) in TestRetireIdempotencyModelProp (all required by their coverage twins).
- Superseding an ACTIVE level with a new GTIN (DeclarePackLevel) still end-dates it while a level above may name it
  (ADR 0011 G7); unchanged, a separate owner decision (ADR 0017 follow-up).
