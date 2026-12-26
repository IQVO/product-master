package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	ce "github.com/cloudevents/sdk-go/v2/event"
	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the OTel instrumentation scope of the Kafka consumer spans.
const tracerName = "github.com/claudioed/product-master/internal/adapters/inbound/kafka"

// startConsumeSpan opens the consumer span of msg, parented to the producer
// context in its headers.
func startConsumeSpan(ctx context.Context, msg kafkago.Message) (context.Context, trace.Span) {
	carrier := propagation.MapCarrier{}
	for _, h := range msg.Headers {
		carrier[h.Key] = string(h.Value)
	}
	return otel.Tracer(tracerName).Start(otel.GetTextMapPropagator().Extract(ctx, carrier),
		"kafka.consume "+msg.Topic,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			semconv.MessagingSystemKey.String("kafka"),
			semconv.MessagingDestinationName(msg.Topic),
			semconv.MessagingOperationName("process"),
		),
	)
}

// markFailed records reason, which must quote nothing from the message, on
// the span of ctx.
func markFailed(ctx context.Context, reason string) {
	span := trace.SpanFromContext(ctx)
	span.RecordError(errors.New(reason))
	span.SetStatus(codes.Error, reason)
}

// describeErr is err's text for logs and spans. A database error keeps only
// its SQLSTATE: server messages quote the offending value.
func describeErr(err error) string {
	var db interface{ SQLState() string }
	if errors.As(err, &db) {
		return "database error SQLSTATE " + db.SQLState()
	}
	return sanitizeErr(err)
}

// dataError says why evt's data does not decode into dst without quoting it:
// the SDK's DataAs error embeds the whole payload.
func dataError(evt ce.Event, dst any) error {
	err := json.Unmarshal(evt.Data(), dst)
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &typeErr):
		return fmt.Errorf("field %q: unexpected JSON type", typeErr.Field)
	case errors.As(err, &syntaxErr):
		return fmt.Errorf("invalid JSON at offset %d", syntaxErr.Offset)
	default:
		return errors.New("data is not the expected JSON document")
	}
}
