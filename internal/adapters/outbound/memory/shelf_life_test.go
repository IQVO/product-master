package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/product-master/internal/domain/product"
)

// The in-memory repository keeps "never declared" apart from a declared NONE,
// like the Postgres one.
func TestProductRepoKeepsTheShelfLife(t *testing.T) {
	ctx := context.Background()
	repo := NewProductRepo()
	p := product.Rehydrate("SKU-1", "Milk", nil, "", product.PhysicalProfile{}, 1)
	if err := repo.Save(ctx, p, 0); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, "SKU-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := got.ShelfLife(); !errors.Is(err, product.ErrShelfLifeNotDeclared) {
		t.Fatalf("never declared: %v", err)
	}
	none := product.RehydrateShelfLife(product.DateBasisNone, nil, 0, 0)
	if err := repo.Save(ctx, got.WithShelfLife(none), 1); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get(ctx, "SKU-1")
	if err != nil {
		t.Fatal(err)
	}
	if rule, err := got.ShelfLife(); err != nil || rule != none {
		t.Fatalf("declared NONE: %+v %v", rule, err)
	}
}
