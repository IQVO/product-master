package mcp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/product-master/internal/application/usecases"
)

func TestToolCallSpans(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.register.Handle(ctx, usecases.RegisterProductCommand{SKU: "SKU-1", Description: "thing"}); err != nil {
		t.Fatal(err)
	}
	session := h.session

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Every registered tool must be a known span label.
	for _, tool := range tools.Tools {
		_, _ = session.CallTool(ctx, &sdk.CallToolParams{Name: tool.Name, Arguments: map[string]any{}})
		last := rec.Ended()[len(rec.Ended())-1]
		if last.Name() != "mcp.tool "+tool.Name {
			t.Errorf("span = %q, want mcp.tool %s", last.Name(), tool.Name)
		}
	}

	calls := []struct {
		tool, sku, span string
		status          codes.Code
	}{
		{"get_product", "SKU-1", "mcp.tool get_product", codes.Unset},
		{"get_product", "SECRET-SKU", "mcp.tool get_product", codes.Error},
		{"SECRET-TOOL", "SKU-1", "mcp.tool unknown", codes.Error},
	}
	for _, c := range calls {
		_, _ = session.CallTool(ctx, &sdk.CallToolParams{Name: c.tool, Arguments: map[string]any{"sku": c.sku}})
		s := rec.Ended()[len(rec.Ended())-1]
		if s.Name() != c.span || s.Status().Code != c.status {
			t.Errorf("%s(%s): span %q status %v", c.tool, c.sku, s.Name(), s.Status())
		}
		if dump := fmt.Sprint(s.Name(), s.Attributes(), s.Events(), s.Status()); strings.Contains(dump, "SECRET") {
			t.Errorf("client text on a span: %s", dump)
		}
	}
}
