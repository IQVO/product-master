package http

import (
	"net/http"

	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// The stacking routes (ADR 0019).

// stackingRequest is the body of PUT .../stacking. The pointer tells a
// missing maxLoadOnTopG from an explicit 0 (nothing on top).
type stackingRequest struct {
	Orientation   string `json:"orientation"`
	MaxLoadOnTopG *int64 `json:"maxLoadOnTopG"`
}

type stackingResponse struct {
	SKU           string `json:"sku"`
	Level         string `json:"level"`
	Orientation   string `json:"orientation"`
	MaxLoadOnTopG int64  `json:"maxLoadOnTopG"`
	Version       int64  `json:"version"`
}

func toStacking(p *product.Product, level product.PackLevel, s product.Stacking) stackingResponse {
	return stackingResponse{
		SKU: string(p.SKU()), Level: string(level), Orientation: string(s.Orientation()),
		MaxLoadOnTopG: s.MaxLoadOnTopG(), Version: p.Version(),
	}
}

// handleDeclareStacking backs PUT /products/{sku}/pack-levels/{level}/stacking:
// 201 when the level had no declaration, else 200.
func (s *Server) handleDeclareStacking(w http.ResponseWriter, r *http.Request) {
	sku, err := skuParam(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	level, err := pathParam(r, "level")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req stackingRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if req.MaxLoadOnTopG == nil {
		writeError(w, r, errMalformedRequest)
		return
	}
	res, err := s.DeclareStacking.Handle(r.Context(), usecases.DeclareStackingCommand{
		SKU: sku, Level: level, Orientation: req.Orientation, MaxLoadOnTopG: *req.MaxLoadOnTopG,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, createdOr200(res.Created), toStacking(res.Product, res.Level, res.Stacking))
}

// handleGetStacking backs GET /products/{sku}/pack-levels/{level}/stacking.
func (s *Server) handleGetStacking(w http.ResponseWriter, r *http.Request) {
	level, err := pathParam(r, "level")
	if err != nil {
		writeError(w, r, err)
		return
	}
	p, err := s.loadProduct(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	packLevel, err := product.ParsePackLevel(level)
	if err != nil {
		writeError(w, r, err)
		return
	}
	stacking, err := p.Stacking(packLevel)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStacking(p, packLevel, stacking))
}
