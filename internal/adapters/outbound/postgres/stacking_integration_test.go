//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/claudioed/product-master/internal/adapters/outbound/postgres"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// A stacking declaration survives a round trip through real Postgres, is
// updated in place, and the table refuses it on a level that cannot have one.
func TestStacking_Postgres_RoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := startPostgresPool(t)
	w := fanoutWriter(pool)
	if _, err := (&usecases.RegisterProduct{Writer: w}).Handle(ctx, usecases.RegisterProductCommand{SKU: "SKU-1", Description: "d"}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []usecases.PackLevelInput{
		{Level: "EACH", GTIN: gtinEach},
		{Level: "CASE", GTIN: gtinCase, ChildGTIN: gtinEach, QtyOfChild: 12},
	} {
		if _, err := (&usecases.DeclarePackLevel{Writer: w}).Handle(ctx, usecases.DeclarePackLevelCommand{SKU: "SKU-1", PackLevelInput: in}); err != nil {
			t.Fatal(err)
		}
	}
	for _, load := range []int64{5000, 0} {
		if _, err := (&usecases.DeclareStacking{Writer: w}).Handle(ctx, usecases.DeclareStackingCommand{SKU: "SKU-1", Level: "CASE", Orientation: "UPRIGHT", MaxLoadOnTopG: load}); err != nil {
			t.Fatal(err)
		}
		got, err := postgres.NewProductRepo(pool).Get(ctx, "SKU-1")
		if err != nil {
			t.Fatal(err)
		}
		s, err := got.Stacking(product.PackLevelCase)
		if err != nil || s.MaxLoadOnTopG() != load || s.Orientation() != product.OrientationUpright {
			t.Fatalf("stored stacking = %+v, %v", s, err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE product_pack_levels SET stacking_orientation = 'ANY', max_load_on_top_g = 0 WHERE level = 'EACH'`); err == nil {
		t.Fatal("the table accepted a stacking declaration on EACH")
	}
}
