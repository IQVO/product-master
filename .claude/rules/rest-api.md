---
paths:
  - "internal/adapters/inbound/http/**"
  - "apis/openapi*.yaml"
  - "apis/openapi/**"
---

# REST API (inbound adapter)

Source of truth: `apis/openapi.yaml`. Keep this list in sync with it.

- `GET  /products?limit=&cursor=&handlingTag=&classified=` -> `ListProducts`
- `PUT  /products/{sku}`                      -> `RegisterProduct` (201 new / 200 updated or unchanged)
- `GET  /products/{sku}`                      -> `GetProduct`
- `PUT  /products/{sku}/classification`       -> `ClassifyProduct` (201 first / 200 replaced or unchanged)
- `GET  /products/{sku}/classification`       -> `GetProduct` (classification part)
- `PUT  /products/{sku}/dimensions/declared`  -> `DeclareDimensions` (200)
- `PUT  /products/{sku}/dimensions/measured`  -> `RecordMeasurement` (200; 409 `stale-measurement`)
- `GET  /products/{sku}/physical-profile`     -> `GetProduct` (physical part)
- `PUT|GET /products/{sku}/pack-levels/{level}/stacking` -> `DeclareStacking` / `GetProduct`
  (ADR 0019; INNER and CASE only; PUT 201 first / 200; slugs `invalid-stacking`,
  `stacking-not-supported-for-level` 422, `stacking-not-declared` 404)
- `GET  /healthz` (liveness only), `GET /readyz` (200 only when not draining AND
  Postgres answers a ping AND a Kafka broker answers a topic-less metadata
  request, cached 3 s, bounded 2 s; 503 `{"status":"not_ready"}` while draining,
  503 `dependency-unavailable` problem naming `postgres`/`kafka` otherwise), `GET /metrics`

## Conventions

- Errors: RFC 7807 `application/problem+json`,
  `type = https://errors.product-master.warehouse-systems.dev/<slug>`. One
  lookup table maps typed errors to (status, slug, title). Slugs:
  `malformed-request`, `invalid-sku`, `invalid-description`,
  `no-handling-tags`, `unknown-handling-tag`, `duplicate-handling-tag`,
  `temperature-class-required`, `temperature-class-not-applicable`,
  `unknown-temperature-class`, `invalid-dot-hazard-class`,
  `dot-hazard-class-not-applicable`, `invalid-dimension`, `invalid-weight`,
  `measured-at-in-future`, `product-not-found`,
  `product-classification-not-found`, `stale-measurement`,
  `concurrent-modification`, `internal-error`, `dependency-unavailable`
  (503, `/readyz` only).
- Request bodies reject unknown fields (`DisallowUnknownFields`).
- Every write is an idempotent PUT, except `POST
  /products/{sku}/pack-levels/{level}/retirements`, which is keyed: send
  `Idempotency-Key` (missing = 400 `idempotency-key-required`, invalid key =
  400 `idempotency-key-invalid`, same key + other request = 409
  `idempotency-key-reused`; replays carry `Idempotency-Replayed: true`;
  ADR 0013). A refusal is stored only when its problem type's replay class is
  FINAL or OUTCOME; a RETRYABLE one is released and retried (ADR 0015). Do not
  add another POST/PATCH without the middleware and an ADR.
- Collection GETs page with `limit` + keyset `cursor`, body `{items,nextCursor}`;
  list limit/cursor errors are `invalid-limit` / `invalid-cursor`, and an
  undeclared query parameter is `unknown-query-parameter` (no longer
  `malformed-request`).
- Auth: none (fleet-wide revert 2026-09-11; `TestNoAuthMiddlewareReintroduced`).
- The classification request/response shapes match inventory-storage's former
  endpoint (plus `classificationSource` and `version`); keep them compatible.
