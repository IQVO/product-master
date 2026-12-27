package kafka

import (
	"testing"

	"github.com/claudioed/product-master/internal/domain/product"
)

// The shelf-life event's exact bytes (ADR 0020): the full rule every time, a
// 0 minimum always sent, a total only when given; integration-only.
func TestEncoder_ShelfLifeGoldenWireFormat(t *testing.T) {
	total := 365
	for name, tc := range map[string]struct {
		basis             string
		total             *int
		atReceipt, atShip int
		data              string
	}{
		"full rule":           {"BEST_BEFORE", &total, 180, 30, `{"sku":"SKU-1","date_basis":"BEST_BEFORE","total_shelf_life_days":365,"min_days_at_receipt":180,"min_days_at_ship":30,"version":4}`},
		"no total":            {"EXPIRY", nil, 0, 0, `{"sku":"SKU-1","date_basis":"EXPIRY","min_days_at_receipt":0,"min_days_at_ship":0,"version":4}`},
		"not date-controlled": {"NONE", nil, 0, 0, `{"sku":"SKU-1","date_basis":"NONE","min_days_at_receipt":0,"min_days_at_ship":0,"version":4}`},
	} {
		t.Run(name, func(t *testing.T) {
			rule, err := product.NewShelfLife(tc.basis, tc.total, tc.atReceipt, tc.atShip)
			if err != nil {
				t.Fatal(err)
			}
			ev := product.ProductShelfLifeDeclared{Header: header(4, 0), ShelfLife: rule}
			want := envelope("ProductShelfLifeDeclared", "2026-10-06T21:00:00Z", tc.data)

			msgs, err := (&FanoutEncoder{NewID: fixedID}).Encode(ev)
			if err != nil || len(msgs) != 1 {
				t.Fatalf("fanout = %+v, %v; want exactly the integration message", msgs, err)
			}
			msg := msgs[0]
			if string(msg.Value) != want {
				t.Fatalf("value:\n got %s\nwant %s", msg.Value, want)
			}
			if msg.Topic != Topic || string(msg.Key) != "SKU-1" || msg.Subject != "SKU-1" ||
				msg.EventType != "com.warehouse.wms.product-master.product.ProductShelfLifeDeclared" ||
				msg.DataSchema != "urn:warehouse:product-master:events:ProductShelfLifeDeclared:v1" {
				t.Fatalf("row = %+v", msg)
			}
			if _, err := (&AnalyticsEncoder{NewID: fixedID}).Encode(ev); err == nil {
				t.Fatal("the analytics stream must refuse a shelf-life declaration")
			}
		})
	}
}
