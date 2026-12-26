package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

// tracerName is the OTel instrumentation scope of the MCP tool spans.
const tracerName = "github.com/claudioed/product-master/internal/adapters/inbound/mcp"

// tracedTools are the registered tool names; anything else a client asks for
// is labelled "unknown", so client text never reaches a span.
var tracedTools = map[string]bool{
	"get_product": true, "list_products": true, "get_product_classification": true,
	"get_physical_profile": true, "resolve_gtin": true, "get_pack_levels": true,
	"declare_pack_level": true, "retire_pack_level": true,
}

// traceToolCalls runs every tools/call, SDK-refused ones included, in one
// span. Error texts quote arguments, so only the fact of failure is recorded.
func traceToolCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.(*mcp.CallToolRequest)
		if !ok {
			return next(ctx, method, req)
		}
		tool := "unknown"
		if call.Params != nil && tracedTools[call.Params.Name] {
			tool = call.Params.Name
		}
		ctx, span := otel.Tracer(tracerName).Start(ctx, "mcp.tool "+tool)
		defer span.End()
		span.SetAttributes(attribute.String("mcp.tool", tool))

		res, err := next(ctx, method, req)
		if result, ok := res.(*mcp.CallToolResult); err != nil || (ok && result != nil && result.IsError) {
			span.SetStatus(codes.Error, "tool call failed")
		}
		return res, err
	}
}
