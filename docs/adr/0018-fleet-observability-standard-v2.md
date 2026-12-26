# ADR 0018: Fleet observability standard v2

## Status

Accepted (2026-12-25). Additive: no API, event, schema, migration or auth
change. Kafka messages keep their payload; only the W3C trace headers differ.

## Context

The fleet's observability standard v2 (reference: order-management) applies to
every deployable. This context set up OTLP export in all binaries but had no
trace ids in logs, no Postgres, Kafka producer or consumer, or MCP spans, an
HTTP chain copied into four routers without a request log, and A2A spans whose
name and status quoted client text.

## Decision

1. `telemetry.WithTraceContext` wraps every binary's JSON log handler.
2. `httpobs.UseObservability` is the only HTTP chain (RequestID, span, duration
   and active-request metrics, request log, recovery), without `/healthz` and
   `/readyz`.
3. Every pgxpool goes through `pgtrace.Instrument`: otelpgx spans and pool
   statistics, no argument values, and errors reduced to their SQLSTATE.
4. One producer span per published message (relay and dead-letter) and one
   consumer span per consumed message. A relayed message that stored a trace
   context now carries the producer span's; one that stored none is unchanged.
5. One span per MCP tool call and A2A skill, labelled from a fixed set of
   names, with no error text.
6. A payload that does not decode is described by field or offset, never by the
   SDK error, which embeds the whole payload, in logs, spans and `x-dlq-error`.
7. `OTEL_SERVICE_NAME` overrides the binary's service name; the chart renders
   it for every component.

No new business counter: `product_master.products.registered` (ADR 0013)
stays. No outbound HTTP client exists, so there is nothing to wrap in
`otelhttp`.

## Consequences

- A consumer's span parent is now the relay's producer span, one hop below the
  request span ADR 0009 described. The trace id is unchanged.
- Fitness test `TestLoggersCarryTraceContextAndPoolsAreTraced` rejects an
  unwrapped JSON handler and an untraced pool.
