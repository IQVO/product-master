//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/claudioed/product-master/internal/adapters/outbound/postgres"
	"github.com/claudioed/product-master/internal/application/repository"
	"github.com/claudioed/product-master/internal/application/usecases"
	"github.com/claudioed/product-master/internal/domain/product"
)

// A shelf-life rule survives a round trip through real Postgres, and a product
// that never declared one is told apart from a declared NONE.
func TestShelfLife_Postgres_RoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := startPostgresPool(t)
	w := fanoutWriter(pool)
	repo := postgres.NewProductRepo(pool)
	for _, sku := range []string{"SKU-1", "SKU-2"} {
		if _, err := (&usecases.RegisterProduct{Writer: w}).Handle(ctx, usecases.RegisterProductCommand{SKU: sku, Description: "d"}); err != nil {
			t.Fatal(err)
		}
	}
	never := func(p *product.Product) {
		t.Helper()
		if _, err := p.ShelfLife(); !errors.Is(err, product.ErrShelfLifeNotDeclared) {
			t.Fatalf("%s never declared a shelf life: %v", p.SKU(), err)
		}
	}
	got, err := repo.Get(ctx, "SKU-1")
	if err != nil {
		t.Fatal(err)
	}
	never(got)

	total := 365
	for _, cmd := range []usecases.DeclareShelfLifeCommand{
		{SKU: "SKU-1", DateBasis: "BEST_BEFORE", TotalDays: &total, MinDaysAtReceipt: 180, MinDaysAtShip: 30},
		{SKU: "SKU-1", DateBasis: "EXPIRY", MinDaysAtReceipt: 20},
		{SKU: "SKU-1", DateBasis: "NONE"},
	} {
		if _, err := (&usecases.DeclareShelfLife{Writer: w}).Handle(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		want, err := product.NewShelfLife(cmd.DateBasis, cmd.TotalDays, cmd.MinDaysAtReceipt, cmd.MinDaysAtShip)
		if err != nil {
			t.Fatal(err)
		}
		if got, err = repo.Get(ctx, "SKU-1"); err != nil {
			t.Fatal(err)
		}
		if rule, err := got.ShelfLife(); err != nil || rule != want {
			t.Fatalf("stored rule = %+v, %v; want %+v", rule, err, want)
		}
	}

	page, err := repo.List(ctx, repository.ListFilter{}, "", 10)
	if err != nil || len(page) != 2 {
		t.Fatalf("list = %v, %v", page, err)
	}
	if rule, err := page[0].ShelfLife(); err != nil || rule.DateBasis() != product.DateBasisNone {
		t.Fatalf("listed NONE = %+v, %v", rule, err)
	}
	never(page[1])
}

// The table refuses every rule the domain refuses.
func TestShelfLife_Postgres_TableRefusesInvalidRules(t *testing.T) {
	ctx := context.Background()
	pool := startPostgresPool(t)
	if _, err := (&usecases.RegisterProduct{Writer: fanoutWriter(pool)}).Handle(ctx, usecases.RegisterProductCommand{SKU: "SKU-2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE products SET shelf_life_date_basis = 'EXPIRY', min_days_at_receipt = 1, min_days_at_ship = 1 WHERE sku = 'SKU-2'`); err != nil {
		t.Fatalf("a valid rule is refused: %v", err)
	}
	const noRule = `UPDATE products SET shelf_life_date_basis = NULL, total_shelf_life_days = NULL, min_days_at_receipt = NULL, min_days_at_ship = NULL WHERE sku = 'SKU-2'`
	if _, err := pool.Exec(ctx, noRule); err != nil {
		t.Fatalf("no rule is refused: %v", err)
	}
	for name, set := range map[string]string{
		"unknown basis":          `shelf_life_date_basis = 'OTHER', min_days_at_receipt = 0, min_days_at_ship = 0`,
		"days without a basis":   `min_days_at_receipt = 0, min_days_at_ship = 0`,
		"total without a basis":  `total_shelf_life_days = 5`,
		"basis without minimums": `shelf_life_date_basis = 'EXPIRY'`,
		"zero total":             `shelf_life_date_basis = 'EXPIRY', total_shelf_life_days = 0, min_days_at_receipt = 0, min_days_at_ship = 0`,
		"total too large":        `shelf_life_date_basis = 'EXPIRY', total_shelf_life_days = 36501, min_days_at_receipt = 0, min_days_at_ship = 0`,
		"negative ship":          `shelf_life_date_basis = 'EXPIRY', min_days_at_receipt = 0, min_days_at_ship = -1`,
		"ship above receipt":     `shelf_life_date_basis = 'EXPIRY', min_days_at_receipt = 1, min_days_at_ship = 2`,
		"receipt above total":    `shelf_life_date_basis = 'EXPIRY', total_shelf_life_days = 1, min_days_at_receipt = 2, min_days_at_ship = 0`,
		"receipt too large":      `shelf_life_date_basis = 'EXPIRY', min_days_at_receipt = 36501, min_days_at_ship = 0`,
		"NONE with a minimum":    `shelf_life_date_basis = 'NONE', min_days_at_receipt = 1, min_days_at_ship = 0`,
		"NONE with a total":      `shelf_life_date_basis = 'NONE', total_shelf_life_days = 1, min_days_at_receipt = 0, min_days_at_ship = 0`,
	} {
		if _, err := pool.Exec(ctx, `UPDATE products SET `+set+` WHERE sku = 'SKU-2'`); err == nil {
			t.Errorf("the table accepted a rule with %s", name)
			// An accepted rule must not make the next one valid.
			if _, err := pool.Exec(ctx, noRule); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The down migration removes exactly what the up migration added: the up one
// applies again and the products are still there.
func TestShelfLife_Postgres_MigrationDownAndUp(t *testing.T) {
	ctx := context.Background()
	pool := startPostgresPool(t)
	if _, err := (&usecases.RegisterProduct{Writer: fanoutWriter(pool)}).Handle(ctx, usecases.RegisterProductCommand{SKU: "SKU-1"}); err != nil {
		t.Fatal(err)
	}
	columns := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'products'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := columns()
	for _, step := range []struct {
		direction string
		want      int
	}{{"down", before - 4}, {"up", before}} {
		sql, err := os.ReadFile("migrations/0005_product_shelf_life." + step.direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil || columns() != step.want {
			t.Fatalf("%s: %v, %d columns, want %d", step.direction, err, columns(), step.want)
		}
	}
	if _, err := postgres.NewProductRepo(pool).Get(ctx, "SKU-1"); err != nil {
		t.Fatal(err)
	}
}
