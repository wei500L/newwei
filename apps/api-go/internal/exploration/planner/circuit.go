package planner

import (
	"sync"
	"time"
)

// Circuit purposes. Buckets are keyed by (orgID, purpose) so one tenant's
// failing planning traffic can never trip another tenant's reflection calls, and
// planning and reflection degrade independently for the same tenant.
const (
	PurposePlan    = "plan"
	PurposeReflect = "reflect"
)

const (
	defaultFailureThreshold = 3
	defaultOpenDuration     = 2 * time.Minute
)

type circuitState int

const (
	circuitClosed circuitState = iota
	circuitOpen
	circuitHalfOpen
)

// circuitKey isolates a breaker bucket. An empty orgID is still a valid bucket,
// but callers always pass the authenticated tenant id.
type circuitKey struct {
	orgID   string
	purpose string
}

type circuitBucket struct {
	state     circuitState
	failures  int
	openUntil time.Time
}

// TenantCircuitBreaker is an in-process breaker keyed by (orgID, purpose).
//
// After FailureThreshold consecutive failures for one bucket it opens for
// OpenDuration and rejects further calls in that bucket only. When the cool-down
// elapses the next Allow flips the bucket to half-open and admits one probe: a
// success closes it, a failure re-opens it for a fresh cool-down.
type TenantCircuitBreaker struct {
	mu               sync.Mutex
	buckets          map[circuitKey]*circuitBucket
	failureThreshold int
	openDuration     time.Duration
	// Now is injectable for tests. Nil means time.Now.
	Now func() time.Time
}

// NewTenantCircuitBreaker builds a breaker with the given threshold and
// cool-down. Non-positive values fall back to the defaults (3 failures / 2m).
func NewTenantCircuitBreaker(failureThreshold int, openDuration time.Duration) *TenantCircuitBreaker {
	if failureThreshold <= 0 {
		failureThreshold = defaultFailureThreshold
	}
	if openDuration <= 0 {
		openDuration = defaultOpenDuration
	}
	return &TenantCircuitBreaker{
		buckets:          make(map[circuitKey]*circuitBucket),
		failureThreshold: failureThreshold,
		openDuration:     openDuration,
	}
}

func (b *TenantCircuitBreaker) now() time.Time {
	if b != nil && b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// bucketLocked returns the bucket for key, creating it in the closed state. The
// caller must hold b.mu.
func (b *TenantCircuitBreaker) bucketLocked(key circuitKey) *circuitBucket {
	bucket, ok := b.buckets[key]
	if !ok {
		bucket = &circuitBucket{state: circuitClosed}
		b.buckets[key] = bucket
	}
	return bucket
}

// Allow reports whether a call may proceed for the bucket. An open bucket
// rejects until its cool-down elapses, then becomes half-open and admits the
// probe.
func (b *TenantCircuitBreaker) Allow(orgID, purpose string) bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	bucket := b.bucketLocked(circuitKey{orgID: orgID, purpose: purpose})
	switch bucket.state {
	case circuitOpen:
		if !b.now().Before(bucket.openUntil) {
			bucket.state = circuitHalfOpen
			return true
		}
		return false
	case circuitHalfOpen:
		return true
	default:
		return true
	}
}

// RecordSuccess closes the bucket and clears its failure streak.
func (b *TenantCircuitBreaker) RecordSuccess(orgID, purpose string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	bucket := b.bucketLocked(circuitKey{orgID: orgID, purpose: purpose})
	bucket.state = circuitClosed
	bucket.failures = 0
	bucket.openUntil = time.Time{}
}

// RecordFailure counts one failure for the bucket and opens it once the streak
// reaches the threshold, or immediately re-opens a half-open bucket.
func (b *TenantCircuitBreaker) RecordFailure(orgID, purpose string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	bucket := b.bucketLocked(circuitKey{orgID: orgID, purpose: purpose})
	bucket.failures++
	if bucket.state == circuitHalfOpen || bucket.failures >= b.failureThreshold {
		bucket.state = circuitOpen
		bucket.openUntil = b.now().Add(b.openDuration)
		bucket.failures = b.failureThreshold
	}
}

// FailureCount reports the current failure streak for a bucket (observability
// and tests). It does not mutate state.
func (b *TenantCircuitBreaker) FailureCount(orgID, purpose string) int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if bucket, ok := b.buckets[circuitKey{orgID: orgID, purpose: purpose}]; ok {
		return bucket.failures
	}
	return 0
}
