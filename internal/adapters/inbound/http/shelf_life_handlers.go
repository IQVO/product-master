package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// The shelf-life routes (ADR 0020).

// optionalDays is a number of days that may be left out. encoding/json calls
// UnmarshalJSON for an explicit null too, which is refused instead of being
// read as "left out".
type optionalDays struct{ value *int }

func (d *optionalDays) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		return errors.New("a number of days must not be null; leave the field out")
	}
	return json.Unmarshal(raw, &d.value)
}

// orZero is the default of both minimums.
func (d optionalDays) orZero() int {
	if d.value == nil {
		return 0
	}
	return *d.value
}

// shelfLifeRequest is the body of PUT .../shelf-life: the whole rule.
type shelfLifeRequest struct {
	DateBasis          string       `json:"dateBasis"`
	TotalShelfLifeDays optionalDays `json:"totalShelfLifeDays"`
	MinDaysAtReceipt   optionalDays `json:"minDaysAtReceipt"`
	MinDaysAtShip      optionalDays `json:"minDaysAtShip"`
}

type shelfLifeResponse struct {
	SKU                string `json:"sku"`
	DateBasis          string `json:"dateBasis"`
	TotalShelfLifeDays int    `json:"totalShelfLifeDays,omitempty"`
	MinDaysAtReceipt   int    `json:"minDaysAtReceipt"`
	MinDaysAtShip      int    `json:"minDaysAtShip"`
	Version            int64  `json:"version"`
}

func toShelfLife(p *product.Product, s product.ShelfLife) shelfLifeResponse {
	total, _ := s.TotalDays()
	return shelfLifeResponse{
		SKU: string(p.SKU()), DateBasis: string(s.DateBasis()), TotalShelfLifeDays: total,
		MinDaysAtReceipt: s.MinDaysAtReceipt(), MinDaysAtShip: s.MinDaysAtShip(), Version: p.Version(),
	}
}

// handleDeclareShelfLife backs PUT /products/{sku}/shelf-life: 201 when the
// product had no declaration, else 200.
func (s *Server) handleDeclareShelfLife(w http.ResponseWriter, r *http.Request) {
	sku, err := skuParam(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req shelfLifeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	res, err := s.DeclareShelfLife.Handle(r.Context(), usecases.DeclareShelfLifeCommand{
		SKU: sku, DateBasis: req.DateBasis, TotalDays: req.TotalShelfLifeDays.value,
		MinDaysAtReceipt: req.MinDaysAtReceipt.orZero(), MinDaysAtShip: req.MinDaysAtShip.orZero(),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, createdOr200(res.Created), toShelfLife(res.Product, res.ShelfLife))
}

// handleGetShelfLife backs GET /products/{sku}/shelf-life: 404
// product-not-found or shelf-life-not-declared; a declared NONE is a 200.
func (s *Server) handleGetShelfLife(w http.ResponseWriter, r *http.Request) {
	p, err := s.loadProduct(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rule, err := p.ShelfLife()
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toShelfLife(p, rule))
}
