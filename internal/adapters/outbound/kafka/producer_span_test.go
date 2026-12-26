package kafka

import (
	"context"
	"errors"
	"testing"

	segmentio "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/product-master/internal/application/outbox"
)

type capturingWriter struct {
	msgs []segmentio.Message
	err  error
}

func (w *capturingWriter) WriteMessages(_ context.Context, msgs ...segmentio.Message) error {
	w.msgs = append(w.msgs, msgs...)
	return w.err
}

func TestRelaySinkOpensOneProducerSpanPerMessage(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})

	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	w := &capturingWriter{}
	err := NewRelaySinkWithWriter(w).Send(context.Background(),
		outbox.Message{Topic: "t", Headers: []outbox.Header{{Key: "traceparent", Value: "00-" + traceID + "-00f067aa0ba902b7-01"}}},
		outbox.Message{Topic: "t"},
	)
	if err != nil {
		t.Fatal(err)
	}
	spans := rec.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(spans))
	}
	first := spans[0]
	if first.SpanKind() != trace.SpanKindProducer || first.Parent().TraceID().String() != traceID {
		t.Fatalf("producer span: kind %v parent %s", first.SpanKind(), first.Parent().TraceID())
	}
	want := "00-" + traceID + "-" + first.SpanContext().SpanID().String() + "-01"
	if got := (headerCarrier{&w.msgs[0]}).Get("traceparent"); got != want || len(w.msgs[0].Headers) != 1 {
		t.Fatalf("sent traceparent = %q (%d headers), want %q", got, len(w.msgs[0].Headers), want)
	}
	if len(w.msgs[1].Headers) != 0 {
		t.Fatalf("a row without trace context must be sent unchanged: %+v", w.msgs[1].Headers)
	}

	w.err = errors.New("broker down")
	if err := NewRelaySinkWithWriter(w).Send(context.Background(), outbox.Message{Topic: "t"}); err == nil {
		t.Fatal("want the write error")
	}
	if got := rec.Ended()[2].Status().Code; got != codes.Error {
		t.Fatalf("failed publish status = %v", got)
	}
}
