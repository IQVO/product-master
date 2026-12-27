package mcp

import (
	"encoding/json"
	"testing"

	"github.com/claudioed/product-master/internal/domain/product"
)

// The product view carries the shelf life (ADR 0020) only where one is
// declared; a declared NONE is shown, and no rule leaves the view as it was.
func TestProductViewCarriesShelfLife(t *testing.T) {
	total := 365
	p := product.Rehydrate("SKU-1", "Milk", nil, "", product.PhysicalProfile{}, 2)
	const head = `{"sku":"SKU-1","description":"Milk","version":2,"physical_profile":{"effective_source":"none","discrepancy":false}`
	for name, tc := range map[string]struct {
		p    *product.Product
		want string
	}{
		"never declared": {p, head + `}`},
		"declared NONE": {p.WithShelfLife(product.RehydrateShelfLife(product.DateBasisNone, nil, 0, 0)),
			head + `,"shelf_life":{"date_basis":"NONE","min_days_at_receipt":0,"min_days_at_ship":0}}`},
		"full rule": {p.WithShelfLife(product.RehydrateShelfLife(product.DateBasisExpiry, &total, 180, 30)),
			head + `,"shelf_life":{"date_basis":"EXPIRY","total_shelf_life_days":365,"min_days_at_receipt":180,"min_days_at_ship":30}}`},
	} {
		got, err := json.Marshal(toProduct(tc.p))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s:\n got %s %v\nwant %s", name, got, err, tc.want)
		}
	}
}
