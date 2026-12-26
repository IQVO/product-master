package kafka

import (
	"testing"

	"github.com/claudioed/product-master/internal/domain/product"
)

// The stacking event's exact bytes (ADR 0019): a 0 load on top is always
// sent, and the event is integration-only.
func TestEncoder_StackingGoldenWireFormat(t *testing.T) {
	stacking, err := product.NewStacking("UPRIGHT", 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := product.ProductStackingDeclared{Header: header(4, 0), Level: product.PackLevelCase, Stacking: stacking}
	want := envelope("ProductStackingDeclared", "2026-10-06T21:00:00Z",
		`{"sku":"SKU-1","level":"CASE","orientation":"UPRIGHT","max_load_on_top_g":0,"version":4}`)

	msgs, err := (&FanoutEncoder{NewID: fixedID}).Encode(ev)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("fanout = %+v, %v; want exactly the integration message", msgs, err)
	}
	msg := msgs[0]
	if string(msg.Value) != want {
		t.Fatalf("value:\n got %s\nwant %s", msg.Value, want)
	}
	if msg.Topic != Topic || string(msg.Key) != "SKU-1" || msg.Subject != "SKU-1" ||
		msg.EventType != "com.warehouse.wms.product-master.product.ProductStackingDeclared" ||
		msg.DataSchema != "urn:warehouse:product-master:events:ProductStackingDeclared:v1" {
		t.Fatalf("row = %+v", msg)
	}
	if _, err := (&AnalyticsEncoder{NewID: fixedID}).Encode(ev); err == nil {
		t.Fatal("the analytics stream must refuse a stacking declaration")
	}
}
