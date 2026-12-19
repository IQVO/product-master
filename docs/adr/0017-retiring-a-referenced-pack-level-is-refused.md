# ADR 0017: Retiring a pack level that an active level names as its child is refused (top-down only)

## Status

Accepted (2026-12-19). Owner decision (claudioed, 2026-12-19): REFUSE, do not
cascade. Amends [ADR 0011](./0011-packaging-hierarchy-with-gs1-gtin.md) (a new
`RetirePackLevel` invariant and error) and extends the class table of
[ADR 0015](./0015-every-problem-type-has-a-replay-class.md) with one row; the
Decision text of both is unchanged.

## Context

`RetirePackLevel` end-dated the active definition of any level, whatever named
it. Retiring the `EACH` while an active `CASE` still named it as `childGtin`
left an ACTIVE case over a RETIRED each: the case's `unitsPerPack` pointed at a
child no consumer would resolve as active, and declaring anything new over that
each was already refused (`pack-level-order`). The model-based tests of PR #154
pinned this as an Observation in `PBT.md`, for the owner to decide.

Two answers were possible: cascade (retire every active level above the target
in the same command) or refuse. Cascading hides side effects on levels the
caller did not name and raises events nobody asked for; it is not how this
aggregate treats any other rule.

## Decision

1. **An aggregate invariant.** `Product.RetirePackLevel` refuses with the typed
   domain error `product.ErrPackLevelInUse` when any ACTIVE level of the same
   product names the target's GTIN as its child. The refusal raises no event
   and changes nothing (version unchanged). The message names every
   referencing level, lowest first, and the level to retire first, e.g.
   `pack level is the child of an active level: EACH 04006381333931 is the child of the active CASE 24006381333935; retire CASE first`.
2. **Top-down only.** The operator retires the parent first, then the child. A
   RETIRED parent never counts, and neither does an active parent of another
   GTIN (an active case over a superseded each does not block the new each).
3. **Check order.** Level, reason, active definition (no-change /
   `pack-level-not-found`), then this check. Retiring a level that is already
   retired stays a no-change 200, referenced or not.
4. **REST.** `POST /products/{sku}/pack-levels/{level}/retirements` answers
   `409 Conflict`, `application/problem+json`, type
   `https://errors.product-master.warehouse-systems.dev/pack-level-in-use`,
   title "The pack level is the child of an active level; retire that level
   first", the referencing level(s) in `detail`.
5. **Replay class FINAL** (ADR 0015 row `pack-level-in-use`): the refusal is
   stored under its `Idempotency-Key` and replayed byte-identical with
   `Idempotency-Replayed: true`.
6. **MCP and A2A.** `retire_pack_level` fails with the tool error
   `pack-level-in-use: ...`; the A2A catalogue maps the error to the same
   409 slug (A2A has no retire skill; the copy keeps one vocabulary).
7. **No event.** A refusal emits nothing; the CloudEvents 1.0 catalogue
   (ADR 0004) is unchanged.

## Judgement call: FINAL although the state can change

ADR 0015 classifies a refusal as FINAL when it depends on the request alone or
on one-way state, and RETRYABLE when another request can clear it. This refusal
is cleared by another request (retiring the parent), so by the letter of
ADR 0015 it would be RETRYABLE, like `pack-level-order`. The owner decided
FINAL: the refusal is a deterministic verdict on THIS request against the
hierarchy, its remedy is a different command (retire the parent), and a client
that then retires the child again is making a new submit and sends a new key.
Consequence: retrying the SAME key after retiring the parent replays the 409
for the 7-day retention; a new key succeeds
(`TestRetire_ReferencedLevelIs409PackLevelInUseStoredFinal`). Reversing this to
RETRYABLE is a one-word change on the catalogue entry plus this row.

## Stored data that already violates the invariant

Rows written before this ADR may hold an ACTIVE level over a RETIRED child.
They still load: `RehydratePackagingHierarchy` / `RehydrateWithPackaging`
validate nothing, the repository and the list/resolve reads are unchanged, and
no migration is run. On such a product retiring the retired child is still a
no-change 200 and retiring the active parent is allowed
(`TestRetireLoadsAndRetiresLegacyDataWithARetiredChild`), so the operator can
clean it up top-down.

## Not decided here (follow-up)

Superseding (declaring a NEW GTIN at an ACTIVE level) still end-dates the old
definition while a level above may name it, exactly as ADR 0011 G7 describes
("a re-declaration of every level above it"). That path is `DeclarePackLevel`,
not `RetirePackLevel`, and is unchanged; whether it should be refused the same
way is a separate owner decision.

## Code

`internal/domain/product/packaging.go` (`ErrPackLevelInUse`),
`internal/domain/product/packaging_declare.go` (`RetirePackLevel`),
`internal/domain/product/packaging_level_def.go` (`activeParentsOf`),
`internal/adapters/inbound/http/errors.go`, `internal/adapters/inbound/mcp/errors.go`,
`internal/adapters/inbound/a2a/mapping.go`, `apis/openapi.yaml`
(`retirePackLevel` 409). Tests: `packaging_retire_in_use_test.go`, the model tests
`TestProductModelProp`, `TestProductServiceModelProp` and
`TestRetireIdempotencyModelProp` (outcome `retire:in-use` / `fresh:in-use`,
`replay:409`), `features/packaging.feature`.
