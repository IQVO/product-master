package kafka

import (
	"context"
	"errors"
	"strconv"
	"time"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/product-master/internal/application/errdesc"
)

// DLQSuffix is appended to a consumed topic to name its dead-letter topic
// (warehouse.product-master.analytics.dlq for the projector).
const DLQSuffix = ".dlq"

// DeadLetterWriter is the subset of *kafkago.Writer a dead-lettering
// consumer needs, so unit tests never need a broker.
type DeadLetterWriter interface {
	WriteMessages(ctx context.Context, msgs ...kafkago.Message) error
	Close() error
}

// dlqBatchTimeout keeps a lone synchronous dead-letter write from waiting
// out kafka-go's 1s default.
const dlqBatchTimeout = 10 * time.Millisecond

// newDLQWriter builds the dead-letter writer for dlqTopic with the fleet's
// sync-writer settings (the same as the outbox RelaySink): the Hash balancer
// on the key (one SKU's poison stays ordered on one partition), RequireAll
// acks (a dead-letter the broker did not store must not let the consumer
// commit past the message), AllowAutoTopicCreation (the DLQ is only written
// on the rare poison path) and a short BatchTimeout. It does not dial.
func newDLQWriter(brokers []string, dlqTopic string) DeadLetterWriter {
	return &kafkago.Writer{
		Addr:                   kafkago.TCP(brokers...),
		Topic:                  dlqTopic,
		Balancer:               &kafkago.Hash{},
		RequiredAcks:           kafkago.RequireAll,
		BatchTimeout:           dlqBatchTimeout,
		AllowAutoTopicCreation: true,
	}
}

// deadLetterMessage is msg's raw key/value/headers plus the x-dlq-* error
// context: source topic/partition/offset, the error and when it failed.
func deadLetterMessage(msg kafkago.Message, cause error, failedAt time.Time) kafkago.Message {
	headers := append([]kafkago.Header{}, msg.Headers...)
	headers = append(headers,
		kafkago.Header{Key: "x-dlq-source-topic", Value: []byte(msg.Topic)},
		kafkago.Header{Key: "x-dlq-source-partition", Value: []byte(strconv.Itoa(msg.Partition))},
		kafkago.Header{Key: "x-dlq-source-offset", Value: []byte(strconv.FormatInt(msg.Offset, 10))},
		kafkago.Header{Key: "x-dlq-error", Value: []byte(errdesc.Safe(cause))},
		kafkago.Header{Key: "x-dlq-failed-at", Value: []byte(failedAt.UTC().Format(time.RFC3339))},
	)
	return kafkago.Message{Key: msg.Key, Value: msg.Value, Headers: headers}
}

// startPublishSpan opens the producer span of a dead-letter publish, a child
// of the failed consume span, and points msg's trace context at it.
func startPublishSpan(ctx context.Context, msg *kafkago.Message) (context.Context, trace.Span) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "kafka.publish dead-letter",
		trace.WithSpanKind(trace.SpanKindProducer))
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if len(carrier) == 0 {
		return ctx, span
	}
	headers := make([]kafkago.Header, 0, len(msg.Headers)+len(carrier))
	for _, h := range msg.Headers {
		if _, replaced := carrier[h.Key]; !replaced {
			headers = append(headers, h)
		}
	}
	for k, v := range carrier {
		headers = append(headers, kafkago.Header{Key: k, Value: []byte(v)})
	}
	msg.Headers = headers
	return ctx, span
}

// Bounded retry while an auto-created DLQ topic has no leader yet.
const (
	dlqTopicReadyAttempts = 40
	dlqTopicReadyBackoff  = 250 * time.Millisecond
)

// writeDLQ publishes msg, retrying (bounded) while the auto-created DLQ topic
// has no leader yet. Any other error, or exhausting the budget, is returned.
func writeDLQ(ctx context.Context, w DeadLetterWriter, msg kafkago.Message) (err error) {
	ctx, span := startPublishSpan(ctx, &msg)
	defer func() {
		if err != nil {
			span.SetStatus(codes.Error, "dead-letter publish failed")
		}
		span.End()
	}()

	for attempt := 0; attempt < dlqTopicReadyAttempts; attempt++ {
		if err = w.WriteMessages(ctx, msg); err == nil || !isTopicNotReady(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(dlqTopicReadyBackoff):
		}
	}
	return err
}

// isTopicNotReady reports whether err only says the topic (or its leader)
// does not exist yet: the transient state right after auto-creation.
func isTopicNotReady(err error) bool {
	var werrs kafkago.WriteErrors
	if errors.As(err, &werrs) {
		for _, e := range werrs {
			if e != nil && !isTopicNotReady(e) {
				return false
			}
		}
		return werrs.Count() > 0
	}
	return errors.Is(err, kafkago.UnknownTopicOrPartition) || errors.Is(err, kafkago.LeaderNotAvailable)
}
