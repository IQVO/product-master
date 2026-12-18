package kafka

import (
	"context"
	"encoding/json"
	"sort"
	"testing"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/product-master/internal/analytics/report"
)

// okProjection accepts every event: with it (and the DLQ that accepts every poison message) each
// outcome of HandleMessage is a deterministic one, and the consumer contract is that those are
// dead-lettered or skipped and returned as nil. An error would retry a poison message forever.
type okProjection struct{}

func (okProjection) Apply(context.Context, report.ProductEvent) (bool, error) { return true, nil }

type okDLQ struct{}

func (okDLQ) WriteMessages(context.Context, ...kafkago.Message) error { return nil }
func (okDLQ) Close() error                                            { return nil }

func analyticsTypesForFuzz() []string {
	types := make([]string, 0, len(analyticsKinds)+1)
	for typ := range analyticsKinds {
		types = append(types, typ)
	}
	sort.Strings(types)
	return append(types, "com.warehouse.wms.somebody.else.Unrelated")
}

// FuzzAnalyticsConsumerEventData: a well-formed CloudEvent envelope around ANY data payload and
// subject never panics the consumer and never makes it return an error.
func FuzzAnalyticsConsumerEventData(f *testing.F) {
	f.Add(uint8(0), "SKU-1", []byte(`{"sku":"SKU-1","version":1}`))
	f.Add(uint8(1), "SKU-1", []byte(`{"sku":"SKU-2","version":1}`))
	f.Add(uint8(2), "", []byte(`{"version":"x"}`))
	f.Add(uint8(3), "SKU-1", []byte(`null`))
	types := analyticsTypesForFuzz()
	h := newAnHarness(okProjection{})
	h.consumer.DLQ = okDLQ{}
	f.Fuzz(func(t *testing.T, typeIdx uint8, subject string, data []byte) {
		env := map[string]any{
			"specversion": "1.0", "id": "ev-1", "source": "/fuzz", "type": types[int(typeIdx)%len(types)], "subject": subject,
			"time": "2026-10-05T12:00:00Z", "datacontenttype": "application/json",
		}
		if json.Valid(data) {
			env["data"] = json.RawMessage(data)
		} else {
			env["data"] = string(data)
		}
		raw, err := json.Marshal(env)
		if err != nil {
			t.Skip()
		}
		if err := h.consumer.HandleMessage(context.Background(), kafkago.Message{Value: raw}); err != nil {
			t.Fatalf("HandleMessage returned %v (subject %q, data %q)", err, subject, data)
		}
	})
}

// FuzzAnalyticsConsumerRawMessage: any bytes on the topic never panic the consumer and never make it
// return an error (a non-CloudEvent is logged and skipped).
func FuzzAnalyticsConsumerRawMessage(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`not json`))
	f.Add([]byte{0x00, 0xff, '{'})
	h := newAnHarness(okProjection{})
	h.consumer.DLQ = okDLQ{}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if err := h.consumer.HandleMessage(context.Background(), kafkago.Message{Value: raw}); err != nil {
			t.Fatalf("HandleMessage returned %v for raw %q", err, raw)
		}
	})
}
