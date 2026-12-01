package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/wei500L/newwei/apps/api-go/internal/bullmq"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// Concurrency bounds for the two exploration consumers. The defaults lift the
// legacy crawlfrontierllm single-thread 1 QPS bottleneck; the clamps keep a
// misconfigured env from spawning an unbounded number of concurrent LLM steps.
const (
	defaultStepConcurrency    = 4
	maxStepConcurrency        = 16
	defaultReflectConcurrency = 2
	maxReflectConcurrency     = 8
)

// StepExecutor is the small interface that decouples the queue runtime from the
// engine. The engine implements ExecuteStep to advance one Observe→Plan→Act tick
// and ExecuteReflect to run the reflection/learning phase for a run.
type StepExecutor interface {
	ExecuteStep(ctx context.Context, orgID, runID string) error
	ExecuteReflect(ctx context.Context, orgID, runID string) error
}

// RuntimeConfig configures the exploration consumer runtime.
type RuntimeConfig struct {
	// RedisClient is the shared command client. The runtime derives its own
	// dedicated blocking clients from its options so it never closes the shared
	// client.
	RedisClient *redis.Client
	// StepConcurrency and ReflectConcurrency are clamped to their allowed ranges;
	// zero falls back to the defaults (4 and 2).
	StepConcurrency    int
	ReflectConcurrency int
	// Executor advances a step tick / reflection. Required.
	Executor StepExecutor
	// Logger is the diagnostic sink; nil falls back to bullmq's log.Printf.
	Logger func(format string, args ...any)
}

// Runtime owns the two exploration BullMQ consumers and their dedicated blocking
// Redis clients. Start verifies both connections and starts the loops; Close
// stops new claims, drains in-flight attempts while their locks keep renewing and
// releases the blocking clients.
type Runtime struct {
	stepWorker      *bullmq.Worker
	reflectWorker   *bullmq.Worker
	stepBlocking    *redis.Client
	reflectBlocking *redis.Client
	started         bool
}

// NewRuntime builds the runtime, clamping concurrency and creating one dedicated
// blocking client per worker. A failure partway through construction releases
// anything already created.
func NewRuntime(cfg RuntimeConfig) (*Runtime, error) {
	if cfg.RedisClient == nil {
		return nil, fmt.Errorf("explorationqueue: runtime requires a redis client")
	}
	if cfg.Executor == nil {
		return nil, fmt.Errorf("explorationqueue: runtime requires a step executor")
	}

	runtime := &Runtime{}

	runtime.stepBlocking = redis.NewClient(cfg.RedisClient.Options())
	stepWorker, err := bullmq.NewWorker(cfg.RedisClient, runtime.stepBlocking, QueueStep, newStepProcessor(cfg.Executor), bullmq.WorkerOptions{
		Prefix:        queuePrefix,
		Name:          "exploration-step",
		Concurrency:   clampStepConcurrency(cfg.StepConcurrency),
		FailurePolicy: explorationFailurePolicy,
		Logger:        cfg.Logger,
	})
	if err != nil {
		_ = runtime.stepBlocking.Close()
		return nil, fmt.Errorf("explorationqueue: build step worker: %w", err)
	}
	runtime.stepWorker = stepWorker

	runtime.reflectBlocking = redis.NewClient(cfg.RedisClient.Options())
	reflectWorker, err := bullmq.NewWorker(cfg.RedisClient, runtime.reflectBlocking, QueueReflect, newReflectProcessor(cfg.Executor), bullmq.WorkerOptions{
		Prefix:        queuePrefix,
		Name:          "exploration-reflect",
		Concurrency:   clampReflectConcurrency(cfg.ReflectConcurrency),
		FailurePolicy: explorationFailurePolicy,
		Logger:        cfg.Logger,
	})
	if err != nil {
		_ = runtime.reflectBlocking.Close()
		_ = runtime.stepWorker.Close(context.Background())
		return nil, fmt.Errorf("explorationqueue: build reflect worker: %w", err)
	}
	runtime.reflectWorker = reflectWorker
	return runtime, nil
}

// Start starts both consumers. It is idempotent only in the sense that a second
// call after a successful start is rejected; a failed reflect start drains the
// step worker before returning the error.
func (r *Runtime) Start(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if r.started {
		return fmt.Errorf("explorationqueue: runtime already started")
	}
	if err := r.stepWorker.Start(ctx); err != nil {
		return fmt.Errorf("explorationqueue: start step worker: %w", err)
	}
	if err := r.reflectWorker.Start(ctx); err != nil {
		_ = r.reflectWorker.Close(context.Background())
		_ = r.stepWorker.Close(context.Background())
		return fmt.Errorf("explorationqueue: start reflect worker: %w", err)
	}
	r.started = true
	return nil
}

// Close drains both consumers and releases their blocking clients. The shared
// command client is owned by main and is not closed here.
func (r *Runtime) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	var errs []error
	if r.stepWorker != nil {
		if err := r.stepWorker.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	} else if r.stepBlocking != nil {
		_ = r.stepBlocking.Close()
	}
	if r.reflectWorker != nil {
		if err := r.reflectWorker.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	} else if r.reflectBlocking != nil {
		_ = r.reflectBlocking.Close()
	}
	r.stepBlocking = nil
	r.reflectBlocking = nil
	r.started = false
	return errors.Join(errs...)
}

// explorationFailurePolicy is the retry policy for both exploration queues. An
// unrecoverable BullMQ error or a domain permanent error is buried without a
// retry; every other error follows the job's own attempts/backoff, retrying with
// exponential backoff until the final attempt.
func explorationFailurePolicy(job *bullmq.Job, err error) bullmq.FailureDecision {
	var unrecoverable *bullmq.UnrecoverableError
	if errors.As(err, &unrecoverable) || domain.IsPermanentError(err) {
		return bullmq.FailureDecision{Final: true, Permanent: true}
	}
	if job.FinalFailure() {
		return bullmq.FailureDecision{Final: true}
	}
	return bullmq.FailureDecision{Final: false, DelayMillis: bullmq.BackoffDelay(job.Backoff(), job.AttemptsMade+1)}
}

// newStepProcessor adapts a decoded StepJobData to the executor. Malformed or
// tenant-less payloads are permanent: retrying cannot fix them.
func newStepProcessor(executor StepExecutor) bullmq.Processor {
	return func(ctx context.Context, job *bullmq.Job) (json.RawMessage, error) {
		var data StepJobData
		if err := json.Unmarshal(job.Data, &data); err != nil {
			return nil, domain.Permanent(fmt.Errorf("explorationqueue: decode step job data: %w", err))
		}
		if data.OrgID == "" || data.RunID == "" {
			return nil, domain.Permanent(errors.New("explorationqueue: step job missing orgId or runId"))
		}
		if err := executor.ExecuteStep(ctx, data.OrgID, data.RunID); err != nil {
			return nil, err
		}
		return nil, nil
	}
}

// newReflectProcessor adapts a decoded ReflectJobData to the executor.
func newReflectProcessor(executor StepExecutor) bullmq.Processor {
	return func(ctx context.Context, job *bullmq.Job) (json.RawMessage, error) {
		var data ReflectJobData
		if err := json.Unmarshal(job.Data, &data); err != nil {
			return nil, domain.Permanent(fmt.Errorf("explorationqueue: decode reflect job data: %w", err))
		}
		if data.OrgID == "" || data.RunID == "" {
			return nil, domain.Permanent(errors.New("explorationqueue: reflect job missing orgId or runId"))
		}
		if err := executor.ExecuteReflect(ctx, data.OrgID, data.RunID); err != nil {
			return nil, err
		}
		return nil, nil
	}
}

// clampStepConcurrency clamps the step consumer concurrency into [1,16], mapping
// zero to the default.
func clampStepConcurrency(concurrency int) int {
	if concurrency <= 0 {
		return defaultStepConcurrency
	}
	if concurrency > maxStepConcurrency {
		return maxStepConcurrency
	}
	return concurrency
}

// clampReflectConcurrency clamps the reflect consumer concurrency into [1,8],
// mapping zero to the default.
func clampReflectConcurrency(concurrency int) int {
	if concurrency <= 0 {
		return defaultReflectConcurrency
	}
	if concurrency > maxReflectConcurrency {
		return maxReflectConcurrency
	}
	return concurrency
}
