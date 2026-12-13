//go:build integration

package kafka_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
	"github.com/testcontainers/testcontainers-go"
	tckafka "github.com/testcontainers/testcontainers-go/modules/kafka"

	inboundkafka "github.com/claudioed/product-master/internal/adapters/inbound/kafka"
	"github.com/claudioed/product-master/internal/adapters/outbound/analyticsstore"
	"github.com/claudioed/product-master/internal/analytics/report"
	"github.com/claudioed/product-master/internal/domain/product"
)

// ADR 0016: a consumer group that joins while its topic does not exist yet
// must pick the topic up once it appears, without a restart. The projector's
// consumer starts BEFORE the analytics topic exists; the topic (and one valid
// event) appear afterwards; the analytical store must converge.
//
// The broker here has topic auto-creation DISABLED and the group coordinator
// is bootstrapped BEFORE the consumer starts. Both matter:
//
//   - A broker that auto-creates topics creates the topic from the consumer's
//     own metadata round trips, so the missing-topic window never exists.
//   - On a fresh cluster the FIRST group join fails for several seconds with
//     Group Coordinator Not Available (the internal offsets topic is still
//     bootstrapping); a topic appearing inside that window beats the first
//     successful join and masks the defect. A throwaway group bootstraps the
//     coordinator first, so the consumer's join succeeds immediately while its
//     topic is still missing: kafka-go's leader then assigns no partitions
//     and, with WatchPartitionChanges off (the default, and this repo's
//     reader), nothing ever triggers the rebalance when the topic appears.

var (
	noAutoCreateOnce    sync.Once
	noAutoCreateBrokers []string
	noAutoCreateErr     error
)

// startKafkaNoAutoCreate starts this file's dedicated Kafka container with
// auto.create.topics.enable=false.
func startKafkaNoAutoCreate(t *testing.T) []string {
	t.Helper()
	noAutoCreateOnce.Do(func() {
		ctx := context.Background()
		container, err := tckafka.Run(ctx, "confluentinc/confluent-local:7.6.1",
			tckafka.WithClusterID("product-master-topic-wait-itest"),
			testcontainers.WithEnv(map[string]string{"KAFKA_AUTO_CREATE_TOPICS_ENABLE": "false"}),
		)
		if err != nil {
			noAutoCreateErr = err
			return
		}
		t.Cleanup(func() { _ = container.Terminate(context.Background()) })
		noAutoCreateBrokers, noAutoCreateErr = container.Brokers(ctx)
	})
	if noAutoCreateErr != nil {
		t.Fatalf("start no-auto-create kafka container: %v", noAutoCreateErr)
	}
	return noAutoCreateBrokers
}

// TestAnalyticsConsumerPicksUpTopicCreatedAfterStart is the red-first
// evidence for the topic-existence wait (ADR 0016): on a fresh cluster the
// analytics topic does not exist until the first product write, and the
// projector's reader joined against the missing topic and stayed silent.
func TestAnalyticsConsumerPicksUpTopicCreatedAfterStart(t *testing.T) {
	brokers := startKafkaNoAutoCreate(t)
	bootstrapGroupCoordinator(t, brokers)
	pool := startAnalyticsPool(t)
	// No createTopic here on purpose: the topic must NOT exist when the
	// consumer starts.
	stamp := time.Now().UnixNano()
	topic := fmt.Sprintf("warehouse.product-master.analytics.late-itest-%d", stamp)
	group := fmt.Sprintf("product-master-analytics-late-itest-%d", stamp)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	consumer := inboundkafka.NewAnalyticsConsumer(brokers, topic, group, analyticsstore.NewProjection(pool), logger)
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { defer close(done); _ = consumer.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done; _ = consumer.Close() })

	// Leave the consumer alone against the missing topic for a while: the
	// group join succeeds (the coordinator is up) and assigns nothing.
	time.Sleep(3 * time.Second)

	// The topic appears, with one valid event on it.
	createTopic(t, brokers[0], topic)
	at := time.Now().UTC().Truncate(time.Second)
	publish(t, brokers, topic, analyticsMessage(t, topic, "evt-late",
		product.ProductRegistered{Header: product.Header{SKU: "SKU-LATE", Version: 1, At: at}}))

	reader := analyticsstore.NewReader(pool)
	waitFor(t, "the consumer picked the topic up after it appeared", func() bool {
		c, err := reader.Coverage(context.Background())
		return err == nil && c == report.CoverageCounts{Products: 1}
	})
}

// bootstrapGroupCoordinator joins a throwaway group on a throwaway topic and
// commits one offset, so the cluster's group coordinator (the internal
// offsets topic) is fully up before the consumer under test starts.
func bootstrapGroupCoordinator(t *testing.T, brokers []string) {
	t.Helper()
	topic := fmt.Sprintf("bootstrap.itest-%d", time.Now().UnixNano())
	createTopic(t, brokers[0], topic)
	publish(t, brokers, topic, kafkago.Message{Key: []byte("boot"), Value: []byte("bootstrap")})
	r := kafkago.NewReader(kafkago.ReaderConfig{Brokers: brokers, Topic: topic, GroupID: "bootstrap-" + topic})
	defer func() { _ = r.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	m, err := r.FetchMessage(ctx)
	if err != nil {
		t.Fatalf("bootstrap reader: %v", err)
	}
	if err := r.CommitMessages(ctx, m); err != nil {
		t.Fatalf("bootstrap commit: %v", err)
	}
}
