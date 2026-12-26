package kafka

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	return rec
}

func TestConsumeAndDeadLetterSpans(t *testing.T) {
	rec := recordSpans(t)
	const remoteTrace = "4bf92f3577b34da6a3ce929d0e0e4736"
	raw := anWire(t, "p1", anTypePre+"ProductRegistered", "SKU-1", anAt, map[string]any{"sku": "SKU-1", "version": "SECRET-VALUE"})
	h := newAnHarness(&recordingProjection{})
	reader := &fakeReader{queue: []kafkago.Message{{
		Topic: "warehouse.product-master.analytics", Value: raw,
		Headers: []kafkago.Header{{Key: "traceparent", Value: []byte("00-" + remoteTrace + "-00f067aa0ba902b7-01")}},
	}}}
	h.consumer.Reader = reader
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.consumer.Run(ctx) }()
	for deadline := time.Now().Add(10 * time.Second); len(reader.commits()) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("message never committed")
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v", err)
	}

	publish := checkConsumeSpans(t, rec, remoteTrace)
	dead := h.dlq.written()
	if len(dead) != 1 {
		t.Fatalf("dead letters = %d", len(dead))
	}
	headers := uniqueHeaders(t, dead[0])
	if want := fmt.Sprintf("00-%s-%s-01", remoteTrace, publish.SpanContext().SpanID()); headers["traceparent"] != want {
		t.Fatalf("dead-letter traceparent = %q, want %q", headers["traceparent"], want)
	}
	if got := headers["x-dlq-error"]; strings.Contains(got, "SECRET-VALUE") || !strings.Contains(got, "version") {
		t.Fatalf("x-dlq-error = %q: want the field named and the value absent", got)
	}
	if logs := h.logs.String(); strings.Contains(logs, "SECRET-VALUE") {
		t.Fatalf("payload in logs: %s", logs)
	}
}

func uniqueHeaders(t *testing.T, msg kafkago.Message) map[string]string {
	t.Helper()
	headers := map[string]string{}
	for _, h := range msg.Headers {
		if _, dup := headers[h.Key]; dup {
			t.Fatalf("duplicate header %s", h.Key)
		}
		headers[h.Key] = string(h.Value)
	}
	return headers
}

// checkConsumeSpans asserts the consume span and returns its dead-letter child.
func checkConsumeSpans(t *testing.T, rec *tracetest.SpanRecorder, remoteTrace string) sdktrace.ReadOnlySpan {
	t.Helper()
	spans := map[string]sdktrace.ReadOnlySpan{}
	for _, s := range rec.Ended() {
		spans[s.Name()] = s
		if dump := fmt.Sprint(s.Attributes(), s.Events(), s.Status()); strings.Contains(dump, "SECRET-VALUE") {
			t.Fatalf("payload on a span: %s", dump)
		}
	}
	consume, publish := spans["kafka.consume warehouse.product-master.analytics"], spans["kafka.publish dead-letter"]
	if consume == nil || publish == nil {
		t.Fatalf("spans = %v", spans)
	}
	if consume.SpanKind() != trace.SpanKindConsumer || consume.Parent().TraceID().String() != remoteTrace || consume.Status().Code != codes.Error {
		t.Fatalf("consume span: kind %v parent %s status %v", consume.SpanKind(), consume.Parent().TraceID(), consume.Status())
	}
	if publish.SpanKind() != trace.SpanKindProducer || publish.Parent().SpanID() != consume.SpanContext().SpanID() {
		t.Fatal("publish span is not a producer child of the consume span")
	}
	return publish
}

type sqlError struct{}

func (sqlError) Error() string    { return `invalid input syntax: "SECRET-VALUE"` }
func (sqlError) SQLState() string { return "22P02" }

func TestDescribeErrDropsDatabaseText(t *testing.T) {
	if got := describeErr(fmt.Errorf("project: %w", sqlError{})); got != "database error SQLSTATE 22P02" {
		t.Fatalf("describeErr = %q", got)
	}
}
