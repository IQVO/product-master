package mcp

import (
	"testing"
	"time"

	"github.com/claudioed/product-master/internal/domain/product"
	"github.com/claudioed/product-master/internal/domain/shared/gs1"
)

// get_pack_levels carries the stacking declaration (ADR 0019) only where one
// is in effect.
func TestPackLevelViewCarriesStacking(t *testing.T) {
	g, err := gs1.ParseGTIN("24006381333935")
	if err != nil {
		t.Fatal(err)
	}
	def := product.RehydratePackLevelDef(product.PackLevelSpec{Level: product.PackLevelCase, GTIN: g, UnitsPerPack: 12}, nil, time.Unix(0, 0), nil)
	if got := toPackLevel(def); got.Stacking != nil {
		t.Fatalf("undeclared stacking = %+v", got.Stacking)
	}
	declared := def.WithStacking(product.RehydrateStacking(product.OrientationUpright, 0))
	if got := toPackLevel(declared); got.Stacking == nil || got.Stacking.Orientation != "UPRIGHT" || got.Stacking.MaxLoadOnTopG != 0 {
		t.Fatalf("declared stacking = %+v", got.Stacking)
	}
}
