// Package queue implements the Exploration Engine V2 asynchronous transport layer:
// the high-concurrency BullMQ producers/consumers for step ticks and reflection,
// the Redis ZSET priority frontier with same-host politeness cooldown, and the
// Redis Pub/Sub realtime event bridge consumed by the Wave 3A SSE handler.
//
// Everything here is tenant-scoped. Queue job payloads always carry orgId and
// runId, every Redis frontier/cooldown key embeds the orgId segment, and the
// event bridge filters strictly by (orgId, runId) so a subscriber never observes
// another tenant's run. The package depends only on internal/bullmq and
// exploration/domain; it never imports the legacy crawlfrontier packages and
// never copies the shared BullMQ Lua state machine.
package queue

// BullMQ queue, job and event-channel names for the exploration pipeline. The
// values are a wire contract shared with the Wave 3A API wiring; changing them
// would orphan in-flight jobs.
const (
	// QueueStep is the BullMQ queue that drives one exploration step tick.
	QueueStep = "exploration-step"
	// QueueReflect is the BullMQ queue that drives the reflection/learning phase.
	QueueReflect = "exploration-reflect"
	// JobNameStep is the job name enqueued on QueueStep.
	JobNameStep = "exploration-run-tick"
	// JobNameReflect is the job name enqueued on QueueReflect.
	JobNameReflect = "exploration-run-reflect"
	// EventChannel is the Redis Pub/Sub channel the realtime run events are
	// published to and the SSE handler subscribes to.
	EventChannel = "exploration:events:v1"
)

// queuePrefix is BullMQ's default key prefix. The exploration queues share it
// with every other api-go producer/consumer so operators see one keyspace.
const queuePrefix = "bull"

// jobAttempts is the retry budget for both queues. A step tick or a reflection
// job that fails transiently is retried three times with exponential backoff
// before it is buried as failed.
const jobAttempts int64 = 3

// jobBackoffDelayMs is the base delay for the exponential retry backoff
// (3s, 6s, 12s across the three attempts).
const jobBackoffDelayMs int64 = 3000

// StepJobData is the strongly typed payload of one exploration step tick. The
// JSON field names are lowerCamel so bullmq.OrgIDFromData can read orgId for the
// per-tenant queue counters; traceId is carried through for log correlation.
type StepJobData struct {
	OrgID   string `json:"orgId"`
	RunID   string `json:"runId"`
	TraceID string `json:"traceId"`
}

// ReflectJobData is the strongly typed payload of one reflection job. It mirrors
// StepJobData so the same tenant/correlation guarantees apply to the reflect
// queue; orgId is required by bullmq.OrgIDFromData.
type ReflectJobData struct {
	OrgID   string `json:"orgId"`
	RunID   string `json:"runId"`
	TraceID string `json:"traceId"`
}

// FrontierEntry is one candidate URL staged into the Redis priority frontier.
// The scheduler folds PriorityScore and FreshnessScore into the ZSET score
// (priority*0.7 + freshness*0.3) and stores URL as the set member.
type FrontierEntry struct {
	URL            string
	PriorityScore  float64
	FreshnessScore float64
}
