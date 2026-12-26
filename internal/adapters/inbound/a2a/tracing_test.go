package a2a

import (
	"fmt"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

func TestSkillSpansCarryNoClientText(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	w := newWire(t, newHarness(t).deps)

	w.skill(t, "SECRET-SKILL", nil)
	w.skill(t, skillProductProfile, map[string]any{"sku": "SECRET-SKU"})

	var names []string
	for _, s := range rec.Ended() {
		if !strings.HasPrefix(s.Name(), "a2a.skill ") {
			continue
		}
		names = append(names, s.Name())
		if dump := fmt.Sprint(s.Name(), s.Attributes(), s.Events(), s.Status()); strings.Contains(dump, "SECRET") {
			t.Fatalf("client text on a span: %s", dump)
		}
		if s.Status().Code != codes.Error {
			t.Fatalf("%s status = %v, want Error", s.Name(), s.Status())
		}
	}
	if fmt.Sprint(names) != "[a2a.skill unknown a2a.skill product_profile]" {
		t.Fatalf("skill spans = %v", names)
	}
}
