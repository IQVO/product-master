---
id: 0019-stackability-and-orientation-are-declared-per-pack-level
slug: /adr/0019-stackability-and-orientation-are-declared-per-pack-level
sidebar_label: "0019: Stackability per pack level"
---

# ADR 0019: Stackability and orientation are declared per pack level

## Status

Accepted (2026-12-26). Extends ADR 0011.

## Context

Pallet building (EP-17) needs to know what may be stacked. No context can know
that today. The dimensions and the hazard facts already live here.

## Decision

- A stacking declaration per `(sku, level)`, for `INNER` and `CASE` only:
  `orientation` (`ANY` or `UPRIGHT`) and `maxLoadOnTopG` (0 to 100000000 g,
  0 = nothing on top).
- `PUT` and `GET /products/{sku}/pack-levels/{level}/stacking`. Agents read it
  as the optional `stacking` field of an item of the MCP tool
  `get_pack_levels` (the tool budget is full, so there is no new tool). There is
  no write tool and no A2A skill.
- A separate event, `ProductStackingDeclared` (CloudEvents, key and subject =
  SKU, integration topic only). `ProductPackLevelDeclared` is unchanged.
- The declaration is part of the pack level definition and versioned with the
  product. Retiring the level, including superseding its GTIN, ends it: a new
  GTIN is a different pack and must be declared again. The end-dated row keeps
  its values as history.
- Which goods may not share a pallet is derived from the classification (DOT
  hazard class, temperature class). There is no second class list.

## Consequences

- A level with no declaration gets the consumer's own conservative default.
- Consumers drop their copy on `ProductPackLevelRetired` for that level.
- Consumers that pin this AsyncAPI or OpenAPI need a pin refresh.
- Migration `0004_product_stacking` adds two nullable columns.

## Rejected

- New fields on `ProductPackLevelDeclared`: it changes a fact many consumers
  already decode.
- An "incompatibility class" list: it duplicates the classification.
