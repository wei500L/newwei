package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// eventPublisherClient is the single Redis command the publisher needs. Keeping
// it to Publish lets the publisher be tested with a fake while *redis.Client
// satisfies it directly.
type eventPublisherClient interface {
	Publish(ctx context.Context, channel string, message interface{}) *redis.IntCmd
}

// compile-time assertion that the shared client can back the publisher.
var _ eventPublisherClient = (*redis.Client)(nil)

// RedisEventPublisher broadcasts strongly typed run events on EventChannel. It
// implements domain.EventPublisher so the engine publishes progress without
// knowing about Redis; the Wave 3A SSE handler subscribes through
// SubscribeRunEvents.
type RedisEventPublisher struct {
	client eventPublisherClient
	now    func() time.Time
}

// compile-time assertion that the publisher satisfies the domain contract.
var _ domain.EventPublisher = (*RedisEventPublisher)(nil)

// NewRedisEventPublisher binds the publisher to the shared Redis client.
func NewRedisEventPublisher(client *redis.Client) *RedisEventPublisher {
	return &RedisEventPublisher{client: client, now: time.Now}
}

// PublishRunEvent marshals the event envelope and PUBLISHes it. EmittedAt is
// stamped (when unset) to the current UTC instant truncated to milliseconds so
// the wire timestamp matches the RFC3339-millisecond contract the SSE layer reads.
func (p *RedisEventPublisher) PublishRunEvent(ctx context.Context, event domain.RunEvent) error {
	if p == nil || p.client == nil {
		return fmt.Errorf("explorationqueue: event publisher is not configured")
	}
	if event.EmittedAt.IsZero() {
		now := p.now
		if now == nil {
			now = time.Now
		}
		event.EmittedAt = now().UTC().Truncate(time.Millisecond)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("explorationqueue: encode run event: %w", err)
	}
	if err := p.client.Publish(ctx, EventChannel, encoded).Err(); err != nil {
		return fmt.Errorf("explorationqueue: publish run event: %w", err)
	}
	return nil
}

// matchesRunEvent reports whether an event belongs to the requested tenant and
// run. An empty selector never matches, so a mis-wired subscription cannot leak
// every tenant's traffic.
func matchesRunEvent(event domain.RunRealtimeEvent, orgID, runID string) bool {
	if orgID == "" || runID == "" {
		return false
	}
	return event.OrgID == orgID && event.RunID == runID
}

// SubscribeRunEvents subscribes to EventChannel and forwards only the events for
// (orgID, runID) on the returned channel. The caller must call the returned
// cancel function to unsubscribe and release the Pub/Sub connection; the channel
// is also closed when ctx is cancelled. Events for any other tenant or run are
// dropped, so the SSE handler never observes cross-tenant traffic.
func SubscribeRunEvents(ctx context.Context, client *redis.Client, orgID, runID string) (<-chan domain.RunRealtimeEvent, func(), error) {
	if client == nil {
		return nil, nil, fmt.Errorf("explorationqueue: subscribe requires a redis client")
	}
	if orgID == "" || runID == "" {
		return nil, nil, fmt.Errorf("explorationqueue: subscribe requires orgId and runId")
	}
	pubsub := client.Subscribe(ctx, EventChannel)
	// Verify the connection/subscription actually established before handing a
	// channel to the handler; a dead Redis must fail loudly rather than hang.
	if err := pubsub.Ping(ctx); err != nil {
		_ = pubsub.Close()
		return nil, nil, fmt.Errorf("explorationqueue: subscribe run events: %w", err)
	}

	events := make(chan domain.RunRealtimeEvent)
	done := make(chan struct{})
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			close(done)
			_ = pubsub.Close()
		})
	}

	go func() {
		defer close(events)
		messages := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case message, ok := <-messages:
				if !ok {
					return
				}
				var event domain.RunRealtimeEvent
				if err := json.Unmarshal([]byte(message.Payload), &event); err != nil {
					continue
				}
				if !matchesRunEvent(event, orgID, runID) {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-done:
					return
				case events <- event:
				}
			}
		}
	}()

	return events, cancel, nil
}
