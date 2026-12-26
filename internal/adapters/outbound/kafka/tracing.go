package kafka

import (
	"context"

	segmentio "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the OTel instrumentation scope of the producer spans.
const tracerName = "github.com/claudioed/product-master/internal/adapters/outbound/kafka"

// startPublishSpans opens one producer span per message, parented to the
// trace context stored with its outbox row. A message that stored one carries
// the producer span's instead; a message without one is sent unchanged.
func startPublishSpans(ctx context.Context, msgs []segmentio.Message) []trace.Span {
	propagator := otel.GetTextMapPropagator()
	spans := make([]trace.Span, len(msgs))
	for i := range msgs {
		carrier := headerCarrier{&msgs[i]}
		traced := carrier.Get("traceparent") != ""
		spanCtx, span := otel.Tracer(tracerName).Start(propagator.Extract(ctx, carrier),
			"kafka.publish "+msgs[i].Topic,
			trace.WithSpanKind(trace.SpanKindProducer),
			trace.WithAttributes(
				semconv.MessagingSystemKey.String("kafka"),
				semconv.MessagingDestinationName(msgs[i].Topic),
				semconv.MessagingOperationName("publish"),
			),
		)
		if traced {
			propagator.Inject(spanCtx, carrier)
		}
		spans[i] = span
	}
	return spans
}

// endPublishSpans records the write's outcome on every span and ends them.
func endPublishSpans(spans []trace.Span, err error) {
	for _, span := range spans {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "publish failed")
		}
		span.End()
	}
}

// headerCarrier adapts a message's headers to the OTel text-map carrier.
type headerCarrier struct{ msg *segmentio.Message }

// Get implements propagation.TextMapCarrier.
func (c headerCarrier) Get(key string) string {
	for _, h := range c.msg.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

// Set implements propagation.TextMapCarrier.
func (c headerCarrier) Set(key, value string) {
	for i, h := range c.msg.Headers {
		if h.Key == key {
			c.msg.Headers[i].Value = []byte(value)
			return
		}
	}
	c.msg.Headers = append(c.msg.Headers, segmentio.Header{Key: key, Value: []byte(value)})
}

// Keys implements propagation.TextMapCarrier.
func (c headerCarrier) Keys() []string {
	keys := make([]string, len(c.msg.Headers))
	for i, h := range c.msg.Headers {
		keys[i] = h.Key
	}
	return keys
}

var _ propagation.TextMapCarrier = headerCarrier{}
