---
id: index
title: Architecture decision records
sidebar_label: ADR index
sidebar_position: 0
slug: /
---

# Architecture decision records

Every ADR of `product-master`, in number order. The Status column is copied
from each ADR's own `## Status` section (one exception, ADR 0011, explained under
[Status notes](#status-notes)); the ADR bodies are immutable, so a
change of decision is recorded in a new ADR that supersedes the old one.

| Number | Title | Status |
| --- | --- | --- |
| [0001](./0001-product-master-bounded-context.md) | product-master as the owner of SKU-level product master data | Accepted (2026-10-06) |
| [0002](./0002-physical-profile-declared-vs-measured.md) | Physical profile, declared versus measured | Accepted (2026-10-06) |
| [0003](./0003-migration-from-inventory-storage.md) | Migrating classification ownership from inventory-storage | Accepted (2026-10-06); companion decisions: inventory-storage ADR 0034 (hand-over) and one ADR in each of order-management, wes-work-planning and fulfillment-execution (local copy instead of live lookup) |
| [0004](./0004-cloudevents-envelope-and-type-catalogue.md) | CloudEvents envelope and type catalogue | Accepted (2026-10-06); per-key ordering amended by 0007 |
| [0005](./0005-mcp-server-adoption.md) | MCP server adoption (read-only, unauthenticated, additive) | Accepted (2026-10-07) |
| [0006](./0006-analytics-read-side.md) | Analytics read side: an analytics stream, a projector and a master data quality report over a separate analytical database | Accepted (2026-10-07); additive |
| [0007](./0007-outbox-relay-attempt-cap.md) | Outbox relay attempt cap (`OUTBOX_MAX_ATTEMPTS`) | Accepted (2026-10-13) |
| [0008](./0008-projector-telemetry-and-environment.md) | The analytics projector sets up telemetry; every backend Deployment sets ENVIRONMENT | Accepted (2026-10-13); additive |
| [0009](./0009-trace-context-crosses-the-outbox.md) | The W3C trace context crosses the outbox to Kafka | Accepted (2026-10-13); additive |
| [0010](./0010-postgres-and-kafka-are-the-only-runtime.md) | Postgres and Kafka are the only runtime (no in-memory mode, no log sink, real `/readyz`) | Accepted (2026-10-19) |
| [0011](./0011-packaging-hierarchy-with-gs1-gtin.md) | Packaging hierarchy with GS1 GTIN; eaches are the ledger unit | Accepted - implemented (the Status line was flipped from "Proposed (2026-10-23)" on 2026-11-14; see [Status notes](#status-notes)); amends 0005 (two MCP write tools) |
| [0012](./0012-a2a-inbound-adapter.md) | A2A inbound adapter (third driving adapter): `product_profile` (read) and `declare_pack_level` (write), delegation only | Accepted (2026-10-29); additive |
| [0013](./0013-adopt-the-fleet-rest-api-guideline.md) | Adopt the fleet REST API guideline: noun route for retirement, `Idempotency-Key` on the one POST (409 reuse, `Idempotency-Replayed`), keyset-paged collections | Accepted (2026-11-01); breaking |
| [0014](./0014-agent-authority-levels-and-complete-mcp-surface.md) | Agent authority levels and complete MCP surface: every tool/skill declares L1 or L3, the handler is stateless (2026-07-28), one resource + one prompt | Accepted (2026-11-02); additive |
| [0015](./0015-every-problem-type-has-a-replay-class.md) | Every problem type has a replay class; a RETRYABLE refusal is not stored (amends 0013 item 2) | Accepted (2026-11-20); additive |
| [0016](./0016-the-analytics-consumer-waits-for-its-topic-before-joining.md) | The analytics consumer waits for its topic to exist before joining its group (topic metadata poll, no upper bound, clean cancel; `/readyz` unchanged) | Accepted (2026-12-13); additive; leaves 0010 decision 5 unchanged |
| [0017](./0017-retiring-a-referenced-pack-level-is-refused.md) | Retiring a pack level that an active level names as its child is refused (`409 pack-level-in-use`, RETRYABLE; top-down only, no cascade) | Accepted (2026-12-19); amends 0011 (new invariant), adds one row to 0015 |
| [0018](./0018-fleet-observability-standard-v2.md) | Fleet observability standard v2: trace ids in logs, one HTTP chain, Postgres, Kafka, MCP and A2A spans | Accepted (2026-12-25); additive; supersedes the "no spans" consequence of 0008 |
| [0019](./0019-stackability-and-orientation-are-declared-per-pack-level.md) | Stackability and orientation are declared per INNER/CASE pack level (`ProductStackingDeclared`; retiring the level ends it) | Accepted (2026-12-26); additive; extends 0011 |
| [0020](./0020-shelf-life-is-declared-per-product.md) | Shelf life is declared per product (`ProductShelfLifeDeclared`; `NONE` is not the same as never declared; consumers enforce it) | Accepted (2026-12-26); additive; extends 0001 |

## Where each decision lives in the code

| ADR | Main code |
| --- | --- |
| 0001 | `internal/domain/product` (the `Product` aggregate), `apis/openapi.yaml`, `apis/asyncapi.yaml` |
| 0002 | `internal/domain/product/physical.go` (declared, measured, effective, 10% discrepancy) |
| 0003 | importer removed at stage E (2026-10-17); `internal/adapters/inbound/kafka/kafka.go` |
| 0004 | `internal/adapters/kafka/cloudevents/cloudevents.go`, `internal/adapters/outbound/kafka/encoder.go` |
| 0005 | `cmd/mcp`, `internal/adapters/inbound/mcp` |
| 0006 | `cmd/product-projector`, `cmd/product-reports`, `internal/analytics/report`, `internal/adapters/outbound/analyticsstore`, `analytics/migrations` |
| 0007 | `internal/adapters/outbound/outbox/relay.go` (`WithMaxAttempts`), `internal/adapters/outbound/postgres/outbox_repository.go` (`claim`), `cmd/api/config.go` (`outboxMaxAttempts`) |
| 0008 | `cmd/product-projector/main.go` (`setupTelemetry`), `charts/product-master/templates/{projector,reports}-deployment.yaml` |
| 0009 | `internal/adapters/outbound/postgres/outbox_repository.go` (`Insert`, `traceHeaders`), `internal/adapters/outbound/kafka/relay_sink.go` |
| 0010 | `cmd/api/{config,adapters,relay,main}.go`, `cmd/mcp/main.go`, `cmd/product-projector/main.go`, `internal/adapters/inbound/http/readiness.go`, `internal/adapters/outbound/kafka/health.go`, `internal/architecture/runtime_no_memory_fitness_test.go`, `charts/product-master/templates/_helpers.tpl` |
| 0011 | `internal/domain/product/packaging.go` (`PackagingHierarchy`), `internal/adapters/outbound/postgres/migrations/0002_product_pack_levels.up.sql`, `apis/openapi.yaml`, `apis/asyncapi.yaml`, `web/src/screens/PackagingScreen.tsx` |
| 0012 | `cmd/a2a`, `internal/adapters/inbound/a2a`, `charts/product-master/templates/a2a-*.yaml` |
| 0013 | `internal/adapters/inbound/http/{idempotency,paging,server}.go`, `internal/adapters/inbound/http/page`, `internal/adapters/outbound/postgres/idempotency_store.go`, `internal/adapters/outbound/postgres/migrations/0003_idempotency_keys.up.sql`, `.spectral.yaml` |
| 0014 | `internal/adapters/inbound/mcp/{authority.go,resources.go,prompts.go,server.go,tools.go}`, `internal/adapters/inbound/a2a/server.go`, `internal/adapters/inbound/mcp/testdata/tool_registry.golden.json`, `internal/architecture/mcp_authority_fitness_test.go` |
| 0015 | `internal/adapters/inbound/http/{errors,idempotency,response,export_test}.go`, `internal/adapters/inbound/http/idempotency_classes_test.go`, `internal/adapters/inbound/http/idempotency_replay_classes_integration_test.go`, `internal/adapters/inbound/http/idempotency_replay_classes_wiring_integration_test.go`, `internal/adapters/inbound/http/retryable_replay_integration_test.go` |
| 0016 | `internal/adapters/inbound/kafka/{topic_wait,analytics_consumer}.go`, `internal/adapters/inbound/kafka/topic_wait_integration_test.go` |
| 0017 | `internal/domain/product/{packaging,packaging_declare,packaging_level_def}.go` (`ErrPackLevelInUse`, `RetirePackLevel`, `activeParentsOf`), `internal/adapters/inbound/http/errors.go`, `internal/adapters/inbound/mcp/errors.go`, `internal/adapters/inbound/a2a/mapping.go` |
| 0018 | `internal/adapters/httpobs`, `internal/adapters/outbound/{telemetry,pgtrace,kafka}`, `internal/adapters/inbound/{kafka,mcp,a2a}` |
| 0019 | `internal/domain/product/stacking.go`, `internal/application/usecases/stacking.go`, `internal/adapters/inbound/http/stacking_handlers.go`, `internal/adapters/outbound/postgres/migrations/0004_product_stacking.up.sql` |
| 0020 | `internal/domain/product/shelf_life.go`, `internal/application/usecases/shelf_life.go`, `internal/adapters/inbound/http/shelf_life_handlers.go`, `internal/adapters/outbound/postgres/migrations/0005_product_shelf_life.up.sql` |

## Status notes

ADR 0011's Status line was never updated after it was built. It was flipped to
Accepted on 2026-11-14; this note keeps the history.

- **0011** (the body read "Proposed (2026-10-23). Nothing in this ADR is built" until 2026-11-14):
  Accepted - implemented, checked against `origin/develop` on 2026-11-13.
  - Design merged in PR #60 (2026-10-24); implementation merged in PR #61
    "feat(packaging): pack levels with GS1 GTINs (ADR 0011)" (2026-10-24, commit `70d8eac`).
  - Schema: `internal/adapters/outbound/postgres/migrations/0002_product_pack_levels.up.sql`.
  - REST (`apis/openapi.yaml`): `GET /products/{sku}/pack-levels` (`listPackLevels`),
    `PUT /products/{sku}/pack-levels/{level}` (`declarePackLevel`),
    `POST /products/{sku}/pack-levels/{level}/retirements` (`retirePackLevel`),
    `PUT /products/{sku}/pack-levels/{level}/measured` (`recordPackLevelMeasurement`),
    `GET /gtins/{gtin}` (`resolveGtin`).
  - MCP write tools `declare_pack_level` and `retire_pack_level`
    (`internal/adapters/inbound/mcp/tools.go`), which amend ADR 0005 as the ADR said.
  - A2A skill `declare_pack_level` (`internal/adapters/inbound/a2a/skills.go`, see ADR 0012).
  - Web Packaging screen: `web/src/screens/PackagingScreen.tsx`.

Back to the [documentation](/docs/intro).
