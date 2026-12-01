package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/wei500L/newwei/apps/api-go/internal/bullmq"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// Producer enqueues exploration step ticks and reflection jobs onto the shared
// internal/bullmq queues. It implements domain.QueueProducer, so the engine and
// API layers schedule work through the domain contract instead of touching Redis
// or the BullMQ wire format directly.
type Producer struct {
	stepQueue    *bullmq.Queue
	reflectQueue *bullmq.Queue
}

// compile-time assertion that Producer satisfies the domain scheduling contract.
var _ domain.QueueProducer = (*Producer)(nil)

// NewProducer builds the producer over the shared Redis command client. The
// client stays owned by main; Producer never closes it.
func NewProducer(client *redis.Client) *Producer {
	return &Producer{
		stepQueue:    bullmq.NewQueue(client, queuePrefix, QueueStep),
		reflectQueue: bullmq.NewQueue(client, queuePrefix, QueueReflect),
	}
}

// stepDeduplicationID is the BullMQ simple-mode deduplication key for a run's
// step tick. While a tick for the run is still waiting/active, a second enqueue
// is deduplicated so the run does not pile up overlapping ticks; the key is
// released once the job finishes and the next tick can be scheduled.
func stepDeduplicationID(runID string) string { return "exploration-tick:" + runID }

// reflectDeduplicationID is the BullMQ deduplication key for a run's reflection
// job, ensuring only one reflection job is queued per run at a time.
func reflectDeduplicationID(runID string) string { return "exploration-reflect:" + runID }

// buildStepJob marshals one step tick payload and resolves its job options.
// It is split out so the payload/options contract (orgId presence, dedup id,
// retry policy, optional anti-crawl delay) is unit-tested without Redis.
func buildStepJob(orgID, runID, traceID string, delay time.Duration) (json.RawMessage, bullmq.JobOptions, error) {
	data, err := json.Marshal(StepJobData{OrgID: orgID, RunID: runID, TraceID: traceID})
	if err != nil {
		return nil, bullmq.JobOptions{}, fmt.Errorf("explorationqueue: encode step job data: %w", err)
	}
	attempts := jobAttempts
	options := bullmq.JobOptions{
		Attempts:      &attempts,
		Backoff:       &bullmq.Backoff{Type: "exponential", Delay: jobBackoffDelayMs},
		Deduplication: &bullmq.Deduplication{ID: stepDeduplicationID(runID)},
	}
	if delay > 0 {
		ms := delay.Milliseconds()
		options.Delay = &ms
	}
	return data, options, nil
}

// buildReflectJob marshals one reflect payload and resolves its job options.
func buildReflectJob(orgID, runID, traceID string) (json.RawMessage, bullmq.JobOptions, error) {
	data, err := json.Marshal(ReflectJobData{OrgID: orgID, RunID: runID, TraceID: traceID})
	if err != nil {
		return nil, bullmq.JobOptions{}, fmt.Errorf("explorationqueue: encode reflect job data: %w", err)
	}
	attempts := jobAttempts
	options := bullmq.JobOptions{
		Attempts:      &attempts,
		Backoff:       &bullmq.Backoff{Type: "exponential", Delay: jobBackoffDelayMs},
		Deduplication: &bullmq.Deduplication{ID: reflectDeduplicationID(runID)},
	}
	return data, options, nil
}

// EnqueueRunTick schedules the next exploration step tick for a run. A positive
// request Delay parks the job in the delayed set first (anti-crawl backoff); the
// deduplication id is per run so overlapping ticks collapse.
func (p *Producer) EnqueueRunTick(ctx context.Context, req domain.EnqueueRunTickRequest) error {
	if p == nil || p.stepQueue == nil {
		return fmt.Errorf("explorationqueue: step producer is not configured")
	}
	if req.OrgID == "" || req.RunID == "" {
		return fmt.Errorf("explorationqueue: enqueue run tick requires orgId and runId")
	}
	data, options, err := buildStepJob(req.OrgID, req.RunID, "", req.Delay)
	if err != nil {
		return err
	}
	if _, err := p.stepQueue.Add(ctx, JobNameStep, data, options); err != nil {
		return fmt.Errorf("explorationqueue: enqueue step tick: %w", err)
	}
	return nil
}

// EnqueueReflect schedules the reflection phase for a run. It shares the retry
// policy of the step queue and deduplicates per run.
func (p *Producer) EnqueueReflect(ctx context.Context, req domain.EnqueueReflectRequest) error {
	if p == nil || p.reflectQueue == nil {
		return fmt.Errorf("explorationqueue: reflect producer is not configured")
	}
	if req.OrgID == "" || req.RunID == "" {
		return fmt.Errorf("explorationqueue: enqueue reflect requires orgId and runId")
	}
	data, options, err := buildReflectJob(req.OrgID, req.RunID, "")
	if err != nil {
		return err
	}
	if _, err := p.reflectQueue.Add(ctx, JobNameReflect, data, options); err != nil {
		return fmt.Errorf("explorationqueue: enqueue reflect: %w", err)
	}
	return nil
}
