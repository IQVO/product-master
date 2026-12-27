---
id: 0020-shelf-life-is-declared-per-product
slug: /adr/0020-shelf-life-is-declared-per-product
sidebar_label: "0020: Shelf life per product"
---

# ADR 0020: Shelf life is declared per product

## Status

Accepted (2026-12-26). Extends ADR 0001.

## Context

Food, cosmetics and medicines carry a date. Receiving must know whether goods
arrive with enough days left, and shipping whether they leave with enough. That
is a rule about what the product is, the same in every building, and no context
holds it today. The date itself is a fact about the goods in one location, so it
belongs to the ledger (inventory-storage), not here.

## Decision

- One shelf-life rule per product, not per pack level: a case and its eaches
  carry the same date.

| Field | Values | Meaning |
| --- | --- | --- |
| `dateBasis` | `EXPIRY`, `BEST_BEFORE`, `NONE` | what the date on the goods means |
| `totalShelfLifeDays` | optional, 1 to 36500 | days from production to the date |
| `minDaysAtReceipt` | 0 to 36500, default 0 | days that must remain when goods arrive |
| `minDaysAtShip` | 0 to 36500, default 0 | days that must remain when goods leave |

- `minDaysAtShip` is at most `minDaysAtReceipt`, which is at most
  `totalShelfLifeDays` when that is given: goods accepted at the door must
  still be shippable, and the door cannot ask for more than a new product has.
- `NONE` declares that the product is not date-controlled. It takes no total and
  both minimums are 0. It exists so that "somebody decided this product has no
  date" can be told from "nobody has looked at this product yet": a declared
  `NONE` answers 200, a product with no declaration answers 404
  `shelf-life-not-declared`. Consumers treat both as undated.
- `PUT` and `GET /products/{sku}/shelf-life`. The `PUT` replaces the whole rule,
  so an omitted field returns to its default. An explicit `null` is refused,
  never read as "omitted". The identical rule changes nothing.
- A separate event, `ProductShelfLifeDeclared` (CloudEvents, key and subject =
  SKU, integration topic only). It carries the full rule every time;
  `total_shelf_life_days` is absent when not given.
- Agents read the rule as the optional `shelf_life` field of the product view of
  the MCP tools `get_product` and `list_products`. The tool budget is full, so
  there is no new tool. There is no write tool and no A2A skill.
- Enforcement is the consumers' job. This context holds no stock and no dates,
  so it cannot refuse a delivery or skip a short-dated unit. Each consumer
  applies the rule from its own local copy.

## Consequences

- A product with no rule behaves exactly as before, on every surface.
- Consumers that pin this AsyncAPI or OpenAPI need a pin refresh.
- A changed rule does not re-judge goods already received; what to do with them
  is a decision of the context that holds them.
- Migration `0005_product_shelf_life` adds four nullable columns to `products`.
- A rule cannot be withdrawn, only replaced; `NONE` is how to switch it off.

## Rejected

- A rule per pack level, like stacking: the levels of one product cannot
  disagree about its date.
- Leaving "not declared" to mean "not date-controlled": a missing declaration
  would hide products nobody has reviewed.
- New fields on `ProductRegistered` or `ProductClassified`: it changes facts
  many consumers already decode.
- Refusing receipts or shipments here: it would need stock and dates that this
  context does not own.
