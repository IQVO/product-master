//go:build integration

package pgtrace_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/product-master/internal/adapters/outbound/analyticsstore"
	"github.com/claudioed/product-master/internal/adapters/outbound/postgres"
)

// Every pool traces its queries, without argument values or error text.
func TestPoolsTraceQueriesWithoutValues(t *testing.T) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.BasicWaitStrategies())
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(container) })
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })

	for name, open := range map[string]any{
		"oltp": postgres.NewPool, "analytics": analyticsstore.NewPool, "reports": analyticsstore.NewReadOnlyPool,
	} {
		t.Run(name, func(t *testing.T) {
			pool, err := openPool(ctx, open, url)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			before := len(rec.Ended())
			spanCtx, parent := tp.Tracer("test").Start(ctx, "parent")
			var n int
			if err := pool.QueryRow(spanCtx, "SELECT $1::text::int", "SECRET-VALUE").Scan(&n); err == nil || !strings.Contains(err.Error(), "SECRET-VALUE") {
				t.Fatalf("caller's error = %v, want the untouched Postgres error", err)
			}
			parent.End()
			failed := false
			for _, s := range rec.Ended()[before:] {
				dump := fmt.Sprint(s.Name(), s.Attributes(), s.Events(), s.Status())
				if strings.Contains(dump, "SECRET-VALUE") {
					t.Fatalf("value on a span: %s", dump)
				}
				failed = failed || (s.Status().Code == codes.Error && strings.Contains(dump, "22P02"))
			}
			if !failed {
				t.Fatal("no span records the failed query with its SQLSTATE")
			}
		})
	}
}

func openPool(ctx context.Context, open any, url string) (*pgxpool.Pool, error) {
	return open.(func(context.Context, string) (*pgxpool.Pool, error))(ctx, url)
}
