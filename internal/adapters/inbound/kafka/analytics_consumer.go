package kafka

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	ce "github.com/cloudevents/sdk-go/v2/event"
	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/product-master/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/product-master/internal/analytics/report"
)

// analyticsEntity is the `entity` segment of every Product event type.
const analyticsEntity = "product"

// skipWarnEvery bounds the WARN lines for skipped (non-CloudEvents) messages:
// the first skip is logged, then at most one line per interval carrying the
// number suppressed since.
const skipWarnEvery = time.Minute

// analyticsKinds maps the FULL CloudEvents type of the five Product events to
// their report.Kind. Every other type on the topic is acknowledged and
// ignored.
var analyticsKinds = func() map[string]report.Kind {
	m := make(map[string]report.Kind, len(report.Kinds()))
	for _, k := range report.Kinds() {
		m[cloudevents.Type(analyticsEntity, string(k))] = k
	}
	return m
}()

// productData is the union of the analytics payload fields the projection
// reads (hand-mirrored from apis/asyncapi.yaml, never imported from the
// domain). Pointers and raw messages distinguish "absent" from zero.
type productData struct {
	SKU         string          `json:"sku"`
	Version     *int64          `json:"version"`
	Declared    json.RawMessage `json:"declared"`
	Measured    json.RawMessage `json:"measured"`
	Discrepancy *bool           `json:"discrepancy"`
}

// AnalyticsConsumer is the projector's consumer: it reads the analytics topic
// under a FIXED, env-supplied consumer group (at-least-once, offsets
// committed only after success -- never a full-replay cache) and folds each
// Product event into the analytical model through report.Projection.
//
// Outcomes per message (ADR 0006 section 5):
//   - not a CloudEvents 1.0 message: skipped and committed past, with a
//     rate-limited WARN;
//   - a valid CloudEvent of any other type: ignored, committed past;
//   - a known type with an unusable payload, or one the store
//     deterministically rejects: dead-lettered at once, committed past;
//   - a transient failure (database down, timeout): the SAME message is
//     retried with capped exponential backoff and the offset is NOT committed;
//     it is never dead-lettered.
type AnalyticsConsumer struct {
	// Reader, when set, is used as-is (unit tests inject a fake); nil means
	// Run builds the real reader, after the topic wait (ADR 0016).
	Reader     Reader
	Projection report.Projection
	DLQ        DeadLetterWriter
	// DLQTopic is recorded in the poison log line.
	DLQTopic string
	Logger   *slog.Logger
	Retry    RetryPolicy

	// Now is the clock of the skip-warning sampler and the x-dlq-failed-at
	// header (time.Now when nil).
	Now func() time.Time

	reader lazyReader // builds the real reader after the wait
	wait   topicWait  // ADR 0016: no group join before the topic exists

	skipsOnce sync.Once
	skips     *skipSampler
	sleep     sleepFunc // test hook; nil => real, ctx-cancellable sleep
}

// NewAnalyticsConsumer constructs the consumer for topic under groupID (an
// env-configured value from the composition root, never a literal). Its
// dead-letter writer targets topic + DLQSuffix. Nothing dials Kafka and no
// group joins here: the reader is built by Run once the topic exists
// (ADR 0016).
func NewAnalyticsConsumer(brokers []string, topic, groupID string, projection report.Projection, logger *slog.Logger) *AnalyticsConsumer {
	return &AnalyticsConsumer{
		Reader:     nil,
		reader:     lazyReader{brokers: brokers, topic: topic, groupID: groupID},
		Projection: projection,
		DLQ:        newDLQWriter(brokers, topic+DLQSuffix),
		DLQTopic:   topic + DLQSuffix,
		Logger:     defaultLogger(logger),
		wait:       newTopicWait(brokers, topic, logger),
	}
}

// Run consumes until ctx is cancelled or the reader fails. It first waits
// for the topic to exist (ADR 0016), then builds the reader and joins.
func (c *AnalyticsConsumer) Run(ctx context.Context) error {
	if err := c.wait.await(ctx); err != nil {
		return err
	}
	loop := consumeLoop{
		reader: c.reader.open(c.Reader),
		handle: c.HandleMessage,
		logger: defaultLogger(c.Logger),
		name:   "analytics consumer",
		retry:  c.Retry,
		sleep:  c.sleep,
	}
	return loop.run(ctx)
}

// Close releases the reader (the injected one, or the one Run built) and
// the dead-letter writer.
func (c *AnalyticsConsumer) Close() error {
	err := c.reader.close(c.Reader)
	if c.DLQ != nil {
		err = errors.Join(err, c.DLQ.Close())
	}
	return err
}

// HandleMessage processes one message; see the type comment for outcomes. A
// non-nil error is always transient (the loop retries the same message).
func (c *AnalyticsConsumer) HandleMessage(ctx context.Context, msg kafkago.Message) error {
	evt, err := cloudevents.Decode(msg.Value)
	if err != nil {
		markFailed(ctx, "not a CloudEvents 1.0 event")
		c.skipped(ctx, msg)
		return nil
	}
	kind, known := analyticsKinds[evt.Type()]
	if !known {
		defaultLogger(c.Logger).DebugContext(ctx, "analytics: ignoring event of another type", "type", sanitizeLog(evt.Type()), "event_id", sanitizeLog(evt.ID()))
		return nil
	}
	pe, err := toProductEvent(kind, evt)
	if err != nil {
		//dlq:deterministic toProductEvent is a pure decode+validation of the event bytes (DataAs, sku/subject match, version/discrepancy presence, ProductEvent.Validate; no ctx, no I/O), so cancellation cannot produce this error and the same bytes always fail
		return c.deadLetter(ctx, msg, err)
	}
	if _, err := c.Projection.Apply(ctx, pe); err != nil {
		if errors.Is(err, report.ErrRejected) {
			//dlq:deterministic only report.ErrRejected reaches here (analyticsstore.classify wraps SQLSTATE class 22/23 only; Memory mirrors the check constraint); every other Apply error, cancellation included, is returned below as transient
			return c.deadLetter(ctx, msg, err)
		}
		return fmt.Errorf("analytics: project %s %s: %w", kind, evt.ID(), err)
	}
	return nil
}

// toProductEvent validates a decoded CloudEvent of a known kind and maps it
// to a report.ProductEvent. Every error is deterministic (the same bytes can
// never pass).
func toProductEvent(kind report.Kind, evt ce.Event) (report.ProductEvent, error) {
	var d productData
	if err := evt.DataAs(&d); err != nil {
		return report.ProductEvent{}, fmt.Errorf("decode %s data: %w", kind, dataError(evt, &productData{}))
	}
	if d.SKU != evt.Subject() {
		return report.ProductEvent{}, fmt.Errorf("%s %s: sku %q does not match subject %q", kind, evt.ID(), d.SKU, evt.Subject())
	}
	if d.Version == nil {
		return report.ProductEvent{}, fmt.Errorf("%s %s: version is required", kind, evt.ID())
	}
	e := report.ProductEvent{Kind: kind, EventID: evt.ID(), At: evt.Time().UTC(), SKU: d.SKU, Version: *d.Version}
	if kind.IsProfile() {
		if d.Discrepancy == nil {
			return report.ProductEvent{}, fmt.Errorf("%s %s: discrepancy is required on a physical profile", kind, evt.ID())
		}
		e.Profile = &report.ProfileState{HasDeclared: present(d.Declared), HasMeasured: present(d.Measured), Discrepancy: *d.Discrepancy}
	}
	if err := e.Validate(); err != nil {
		return report.ProductEvent{}, err
	}
	return e, nil
}

// present reports whether an optional JSON object was set: absent and
// `null` both mean "not set".
func present(raw json.RawMessage) bool {
	return len(raw) > 0 && !bytes.Equal(raw, []byte("null"))
}

func (c *AnalyticsConsumer) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// skipped logs a skipped non-CloudEvents message, sampled.
func (c *AnalyticsConsumer) skipped(ctx context.Context, msg kafkago.Message) {
	c.skipsOnce.Do(func() { c.skips = &skipSampler{every: skipWarnEvery, now: c.now} })
	if emit, suppressed := c.skips.allow(); emit {
		defaultLogger(c.Logger).WarnContext(ctx, "analytics: skipping message that is not a CloudEvents 1.0 event (further skips are counted, not logged, until the next interval)",
			"error", "not a CloudEvents 1.0 event", "topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "suppressed_since_last_warning", suppressed)
	}
}

// deadLetter publishes the raw, unmodified message to the DLQ with error
// context in headers, then lets the loop commit past it. A DLQ write failure
// is returned (transient: the loop retries the message) so a poison message
// is never lost.
func (c *AnalyticsConsumer) deadLetter(ctx context.Context, msg kafkago.Message, cause error) error {
	markFailed(ctx, "message dead-lettered")
	defaultLogger(c.Logger).ErrorContext(ctx, "analytics: dead-lettering a message that can never be projected",
		"error", describeErr(cause), "dlq_topic", c.DLQTopic, "partition", msg.Partition, "offset", msg.Offset)
	if err := writeDLQ(ctx, c.DLQ, deadLetterMessage(msg, cause, c.now())); err != nil {
		return fmt.Errorf("analytics: publish to dead-letter topic %s: %w", c.DLQTopic, err)
	}
	return nil
}

// skipSampler lets the first call through, then at most one per interval,
// reporting how many were suppressed in between.
type skipSampler struct {
	mu         sync.Mutex
	every      time.Duration
	now        func() time.Time
	last       time.Time
	suppressed int64
}

func (s *skipSampler) allow() (emit bool, suppressed int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.last.IsZero() || now.Sub(s.last) >= s.every {
		suppressed, s.suppressed, s.last = s.suppressed, 0, now
		return true, suppressed
	}
	s.suppressed++
	return false, 0
}
