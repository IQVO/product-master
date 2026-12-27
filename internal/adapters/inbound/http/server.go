// Package http is the REST inbound adapter: every route of apis/openapi.yaml
// on a chi router, RFC 7807 problem documents for every error, and the
// liveness/readiness/metrics endpoints. It has no auth middleware (fleet
// decision 2026-09-11; internal/architecture's TestNoAuthMiddlewareReintroduced).
package http

import (
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"github.com/claudioed/product-master/internal/adapters/httpobs"
	"github.com/claudioed/product-master/internal/application/ports"
	"github.com/claudioed/product-master/internal/application/usecases"
)

// DefaultServiceName labels this service for telemetry.
const DefaultServiceName = "product-master"

// defaultCORSAllowedOrigins is the local-dev default for
// CORS_ALLOWED_ORIGINS (comma-separated).
const defaultCORSAllowedOrigins = "http://localhost:5173"

// Server holds the use cases the handlers call.
type Server struct {
	RegisterProduct   *usecases.RegisterProduct
	ClassifyProduct   *usecases.ClassifyProduct
	DeclareDimensions *usecases.DeclareDimensions
	RecordMeasurement *usecases.RecordMeasurement
	GetProduct        *usecases.GetProduct
	ListProducts      *usecases.ListProducts

	// The packaging hierarchy (ADR 0011).
	DeclarePackLevel           *usecases.DeclarePackLevel
	RetirePackLevel            *usecases.RetirePackLevel
	RecordPackLevelMeasurement *usecases.RecordPackLevelMeasurement
	ResolveGTIN                *usecases.ResolveGTIN

	// Stacking (ADR 0019).
	DeclareStacking *usecases.DeclareStacking

	// Shelf life (ADR 0020).
	DeclareShelfLife *usecases.DeclareShelfLife

	// Idempotency backs the Idempotency-Key middleware of every POST/PATCH
	// route (REST API guideline); required.
	Idempotency ports.IdempotencyStore

	// Readiness backs GET /readyz; nil means always ready.
	Readiness *Readiness
	// Metrics backs GET /metrics (a Prometheus handler built by cmd/);
	// nil leaves the route unregistered.
	Metrics http.Handler
}

// NewRouter builds the chi router for every endpoint in
// .claude/rules/rest-api.md. httpobs runs first so every handler runs inside
// a span labelled with the route pattern (e.g. "/products/{sku}").
func NewRouter(s *Server) http.Handler {
	r := chi.NewRouter()
	httpobs.UseObservability(r, r, DefaultServiceName, slog.Default())
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   corsAllowedOrigins(),
		AllowedMethods:   []string{http.MethodGet, http.MethodPut, http.MethodPost, http.MethodPatch},
		AllowedHeaders:   []string{"Accept", "Content-Type", IdempotencyKeyHeader},
		ExposedHeaders:   []string{IdempotencyReplayedHeader},
		AllowCredentials: false,
	}))

	r.Get("/healthz", handleHealthz)
	r.Get("/readyz", s.handleReadyz)
	if s.Metrics != nil {
		r.Method(http.MethodGet, "/metrics", s.Metrics)
	}

	r.Get("/products", s.handleListProducts)
	r.Put("/products/{sku}", s.handleRegisterProduct)
	r.Get("/products/{sku}", s.handleGetProduct)
	r.Put("/products/{sku}/classification", s.handleClassifyProduct)
	r.Get("/products/{sku}/classification", s.handleGetClassification)
	r.Put("/products/{sku}/dimensions/declared", s.handleDeclareDimensions)
	r.Put("/products/{sku}/dimensions/measured", s.handleRecordMeasurement)
	r.Get("/products/{sku}/physical-profile", s.handleGetPhysicalProfile)
	r.Put("/products/{sku}/shelf-life", s.handleDeclareShelfLife)
	r.Get("/products/{sku}/shelf-life", s.handleGetShelfLife)

	r.Get("/gtins/{gtin}", s.handleResolveGTIN)
	r.Get("/products/{sku}/pack-levels", s.handleListPackLevels)
	r.Put("/products/{sku}/pack-levels/{level}", s.handleDeclarePackLevel)
	r.With(requireIdempotencyKey(s.Idempotency)).Post("/products/{sku}/pack-levels/{level}/retirements", s.handleRetirePackLevel)
	r.Put("/products/{sku}/pack-levels/{level}/measured", s.handleRecordPackLevelMeasurement)
	r.Put("/products/{sku}/pack-levels/{level}/stacking", s.handleDeclareStacking)
	r.Get("/products/{sku}/pack-levels/{level}/stacking", s.handleGetStacking)
	return r
}

func corsAllowedOrigins() []string {
	raw := os.Getenv("CORS_ALLOWED_ORIGINS")
	if raw == "" {
		raw = defaultCORSAllowedOrigins
	}
	parts := strings.Split(raw, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusBody{Status: "ok"})
}
