package queue

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/wei500L/newwei/apps/api-go/internal/bullmq"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// TestStepJobDataCarriesOrgID verifies the step payload serializes orgId (the key
// bullmq.OrgIDFromData reads), runId and traceId.
func TestStepJobDataCarriesOrgID(t *testing.T) {
	data, err := json.Marshal(StepJobData{OrgID: "org-1", RunID: "run-1", TraceID: "trace-1"})
	if err != nil {
		t.Fatalf("marshal step job data: %v", err)
	}
	if got := bullmq.OrgIDFromData(data); got != "org-1" {
		t.Fatalf("OrgIDFromData = %q, want org-1", got)
	}
	assertJSONKeys(t, data, "orgId", "runId", "traceId")
}

// TestReflectJobDataCarriesOrgID verifies the reflect payload carries the same
// tenant and correlation keys.
func TestReflectJobDataCarriesOrgID(t *testing.T) {
	data, err := json.Marshal(ReflectJobData{OrgID: "org-2", RunID: "run-2", TraceID: "trace-2"})
	if err != nil {
		t.Fatalf("marshal reflect job data: %v", err)
	}
	if got := bullmq.OrgIDFromData(data); got != "org-2" {
		t.Fatalf("OrgIDFromData = %q, want org-2", got)
	}
	assertJSONKeys(t, data, "orgId", "runId", "traceId")
}

// TestBuildStepJobOptions verifies the dedup id, retry policy and optional delay.
func TestBuildStepJobOptions(t *testing.T) {
	data, options, err := buildStepJob("org-1", "run-1", "trace-1", 0)
	if err != nil {
		t.Fatalf("buildStepJob: %v", err)
	}
	if got := bullmq.OrgIDFromData(data); got != "org-1" {
		t.Fatalf("OrgIDFromData = %q, want org-1", got)
	}
	if options.Deduplication == nil || options.Deduplication.ID != "exploration-tick:run-1" {
		t.Fatalf("deduplication = %+v, want exploration-tick:run-1", options.Deduplication)
	}
	if options.Attempts == nil || *options.Attempts != 3 {
		t.Fatalf("attempts = %v, want 3", options.Attempts)
	}
	backoff, ok := options.Backoff.(*bullmq.Backoff)
	if !ok || backoff.Type != "exponential" || backoff.Delay != 3000 {
		t.Fatalf("backoff = %#v, want exponential/3000", options.Backoff)
	}
	if options.Delay != nil {
		t.Fatalf("delay = %v, want nil", *options.Delay)
	}

	_, delayed, err := buildStepJob("org-1", "run-1", "", 5*time.Second)
	if err != nil {
		t.Fatalf("buildStepJob with delay: %v", err)
	}
	if delayed.Delay == nil || *delayed.Delay != 5000 {
		t.Fatalf("delay = %v, want 5000ms", delayed.Delay)
	}
}

// TestBuildReflectJobOptions verifies the reflect dedup id and retry policy.
func TestBuildReflectJobOptions(t *testing.T) {
	data, options, err := buildReflectJob("org-1", "run-1", "")
	if err != nil {
		t.Fatalf("buildReflectJob: %v", err)
	}
	if got := bullmq.OrgIDFromData(data); got != "org-1" {
		t.Fatalf("OrgIDFromData = %q, want org-1", got)
	}
	if options.Deduplication == nil || options.Deduplication.ID != "exploration-reflect:run-1" {
		t.Fatalf("deduplication = %+v, want exploration-reflect:run-1", options.Deduplication)
	}
	if options.Attempts == nil || *options.Attempts != 3 {
		t.Fatalf("attempts = %v, want 3", options.Attempts)
	}
}

// TestExplorationFailurePolicyPermanent pins the no-retry rule for permanent and
// unrecoverable errors.
func TestExplorationFailurePolicyPermanent(t *testing.T) {
	job := retryableJob()
	cases := map[string]error{
		"domain permanent": domain.Permanent(errors.New("bad payload")),
		"unrecoverable":    bullmq.Unrecoverable(errors.New("cannot fix")),
	}
	for name, err := range cases {
		decision := explorationFailurePolicy(job, err)
		if !decision.Final || !decision.Permanent {
			t.Fatalf("%s: decision = %+v, want Final+Permanent", name, decision)
		}
	}
}

// TestExplorationFailurePolicyRetriesThenFinal pins the attempts/backoff path.
func TestExplorationFailurePolicyRetriesThenFinal(t *testing.T) {
	job := retryableJob()
	decision := explorationFailurePolicy(job, errors.New("transient"))
	if decision.Final {
		t.Fatalf("attempt 1: decision = %+v, want retry", decision)
	}
	if decision.DelayMillis != 3000 {
		t.Fatalf("attempt 1 delay = %d, want 3000", decision.DelayMillis)
	}

	job.AttemptsMade = 2 // attemptsMade+1 == attempts -> last attempt
	decision = explorationFailurePolicy(job, errors.New("transient"))
	if !decision.Final {
		t.Fatalf("last attempt: decision = %+v, want final", decision)
	}
}

// TestClampConcurrency pins the step/reflect concurrency clamps.
func TestClampConcurrency(t *testing.T) {
	if got := clampStepConcurrency(0); got != defaultStepConcurrency {
		t.Fatalf("step default = %d, want %d", got, defaultStepConcurrency)
	}
	if got := clampStepConcurrency(99); got != maxStepConcurrency {
		t.Fatalf("step max = %d, want %d", got, maxStepConcurrency)
	}
	if got := clampStepConcurrency(3); got != 3 {
		t.Fatalf("step passthrough = %d, want 3", got)
	}
	if got := clampReflectConcurrency(0); got != defaultReflectConcurrency {
		t.Fatalf("reflect default = %d, want %d", got, defaultReflectConcurrency)
	}
	if got := clampReflectConcurrency(99); got != maxReflectConcurrency {
		t.Fatalf("reflect max = %d, want %d", got, maxReflectConcurrency)
	}
}

// TestStepProcessorExecutesAndMarksBadPayloadPermanent verifies decoding, tenant
// pass-through and the permanent classification of a corrupt payload.
func TestStepProcessorExecutesAndMarksBadPayloadPermanent(t *testing.T) {
	executor := &fakeExecutor{}
	processor := newStepProcessor(executor)

	_, err := processor(context.Background(), &bullmq.Job{Data: json.RawMessage(`{"orgId":"org-1","runId":"run-1","traceId":"t"}`)})
	if err != nil {
		t.Fatalf("process valid step: %v", err)
	}
	if executor.stepCalls != 1 || executor.lastOrgID != "org-1" || executor.lastRunID != "run-1" {
		t.Fatalf("executor = %+v, want one call for org-1/run-1", executor)
	}

	_, err = processor(context.Background(), &bullmq.Job{Data: json.RawMessage(`{bad`)})
	if err == nil || !domain.IsPermanentError(err) {
		t.Fatalf("corrupt payload err = %v, want permanent", err)
	}

	_, err = processor(context.Background(), &bullmq.Job{Data: json.RawMessage(`{"runId":"run-1"}`)})
	if err == nil || !domain.IsPermanentError(err) {
		t.Fatalf("missing orgId err = %v, want permanent", err)
	}
}

// TestFrontierPushScoresAndPopOrder verifies the score formula, TTL refresh and
// highest-first atomic pop.
func TestFrontierPushScoresAndPopOrder(t *testing.T) {
	ctx := context.Background()
	store := newFakeFrontierStore()
	scheduler := &RedisFrontierScheduler{store: store, ttl: frontierTTL}

	err := scheduler.PushCandidates(ctx, "org-1", "run-1", []FrontierEntry{
		{URL: "https://a.example", PriorityScore: 1.0, FreshnessScore: 0.0},
		{URL: "https://b.example", PriorityScore: 0.0, FreshnessScore: 1.0},
	})
	if err != nil {
		t.Fatalf("push candidates: %v", err)
	}
	key := frontierKey("org-1", "run-1")
	if got := store.zsets[key]["https://a.example"]; math.Abs(got-0.7) > 1e-9 {
		t.Fatalf("a score = %v, want 0.7", got)
	}
	if got := store.zsets[key]["https://b.example"]; math.Abs(got-0.3) > 1e-9 {
		t.Fatalf("b score = %v, want 0.3", got)
	}
	if got := store.expirations[key]; got != frontierTTL {
		t.Fatalf("frontier ttl = %v, want %v", got, frontierTTL)
	}

	top, err := scheduler.PopTop(ctx, "org-1", "run-1", 1)
	if err != nil {
		t.Fatalf("pop top: %v", err)
	}
	if len(top) != 1 || top[0] != "https://a.example" {
		t.Fatalf("pop top = %v, want [https://a.example]", top)
	}

	rest, err := scheduler.PopTop(ctx, "org-1", "run-1", 10)
	if err != nil {
		t.Fatalf("pop rest: %v", err)
	}
	if len(rest) != 1 || rest[0] != "https://b.example" {
		t.Fatalf("pop rest = %v, want [https://b.example]", rest)
	}

	if _, err := scheduler.PopTop(ctx, "org-1", "run-1", 0); err != nil {
		t.Fatalf("pop zero: %v", err)
	}
}

// TestFrontierOrgIsolation verifies one tenant cannot pop another tenant's
// frontier.
func TestFrontierOrgIsolation(t *testing.T) {
	ctx := context.Background()
	store := newFakeFrontierStore()
	scheduler := &RedisFrontierScheduler{store: store, ttl: frontierTTL}

	if err := scheduler.PushCandidates(ctx, "org-1", "run-1", []FrontierEntry{{URL: "https://a.example", PriorityScore: 1}}); err != nil {
		t.Fatalf("push: %v", err)
	}
	top, err := scheduler.PopTop(ctx, "org-2", "run-1", 10)
	if err != nil {
		t.Fatalf("pop other org: %v", err)
	}
	if len(top) != 0 {
		t.Fatalf("other org popped %v, want none", top)
	}
}

// TestHostCooldown verifies the SET NX PX politeness gap and per-org isolation.
func TestHostCooldown(t *testing.T) {
	ctx := context.Background()
	current := time.Unix(1000, 0).UTC()
	store := newFakeFrontierStore()
	store.now = func() time.Time { return current }
	scheduler := &RedisFrontierScheduler{store: store, ttl: frontierTTL}

	acquired, err := scheduler.AcquireHostCooldown(ctx, "org-1", "example.com", 2*time.Second)
	if err != nil || !acquired {
		t.Fatalf("first acquire = %v/%v, want true", acquired, err)
	}
	acquired, err = scheduler.AcquireHostCooldown(ctx, "org-1", "example.com", 2*time.Second)
	if err != nil {
		t.Fatalf("second acquire: %v", err)
	}
	if acquired {
		t.Fatalf("second acquire = true, want blocked by cooldown")
	}

	current = current.Add(3 * time.Second)
	acquired, err = scheduler.AcquireHostCooldown(ctx, "org-1", "example.com", 2*time.Second)
	if err != nil || !acquired {
		t.Fatalf("acquire after gap = %v/%v, want true", acquired, err)
	}

	// A different tenant has an independent cooldown key.
	acquired, err = scheduler.AcquireHostCooldown(ctx, "org-2", "example.com", 2*time.Second)
	if err != nil || !acquired {
		t.Fatalf("other org acquire = %v/%v, want true", acquired, err)
	}
}

// TestClearRun verifies ClearRun deletes only the run's frontier key.
func TestClearRun(t *testing.T) {
	ctx := context.Background()
	store := newFakeFrontierStore()
	scheduler := &RedisFrontierScheduler{store: store, ttl: frontierTTL}
	if err := scheduler.PushCandidates(ctx, "org-1", "run-1", []FrontierEntry{{URL: "https://a.example", PriorityScore: 1}}); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := scheduler.ClearRun(ctx, "org-1", "run-1"); err != nil {
		t.Fatalf("clear run: %v", err)
	}
	if _, ok := store.zsets[frontierKey("org-1", "run-1")]; ok {
		t.Fatalf("frontier key still present after ClearRun")
	}
}

// TestMatchesRunEventTenantIsolation verifies the event filter drops every
// non-matching tenant/run and refuses an empty selector.
func TestMatchesRunEventTenantIsolation(t *testing.T) {
	event := domain.RunRealtimeEvent{OrgID: "org-1", RunID: "run-1"}
	cases := []struct {
		name         string
		orgID, runID string
		want         bool
	}{
		{"match", "org-1", "run-1", true},
		{"other org", "org-2", "run-1", false},
		{"other run", "org-1", "run-2", false},
		{"empty org", "", "run-1", false},
		{"empty run", "org-1", "", false},
	}
	for _, tc := range cases {
		if got := matchesRunEvent(event, tc.orgID, tc.runID); got != tc.want {
			t.Fatalf("%s: matchesRunEvent = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestRedisEventPublisherPublish verifies channel selection, JSON round-trip and
// automatic EmittedAt stamping.
func TestRedisEventPublisherPublish(t *testing.T) {
	client := &fakeEventClient{}
	stamp := time.Unix(1700000000, 123000000).UTC()
	publisher := &RedisEventPublisher{client: client, now: func() time.Time { return stamp }}

	event := domain.RunRealtimeEvent{
		Kind:  domain.RunEventKindState,
		OrgID: "org-1",
		RunID: "run-1",
		State: &domain.RunStateSnapshot{RunID: "run-1", Status: domain.RunStatusExploring},
	}
	if err := publisher.PublishRunEvent(context.Background(), event); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if !client.published || client.channel != EventChannel {
		t.Fatalf("published=%v channel=%q, want true/%q", client.published, client.channel, EventChannel)
	}
	var decoded domain.RunRealtimeEvent
	if err := json.Unmarshal(client.message, &decoded); err != nil {
		t.Fatalf("decode published event: %v", err)
	}
	if decoded.OrgID != "org-1" || decoded.RunID != "run-1" || decoded.Kind != domain.RunEventKindState {
		t.Fatalf("decoded event = %+v", decoded)
	}
	if !decoded.EmittedAt.Equal(stamp.Truncate(time.Millisecond)) {
		t.Fatalf("emittedAt = %v, want %v", decoded.EmittedAt, stamp.Truncate(time.Millisecond))
	}
}

// assertJSONKeys fails when any required key is absent from the JSON object.
func assertJSONKeys(t *testing.T, data json.RawMessage, keys ...string) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("decode job data: %v", err)
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			t.Fatalf("job data missing key %q: %s", key, data)
		}
	}
}

// retryableJob builds a job with the exploration retry policy (attempts=3,
// exponential backoff base 3000ms) and no finished attempts.
func retryableJob() *bullmq.Job {
	return &bullmq.Job{
		Opts: json.RawMessage(`{"attempts":3,"backoff":{"type":"exponential","delay":3000}}`),
	}
}

// fakeExecutor records ExecuteStep/ExecuteReflect calls for the processor tests.
type fakeExecutor struct {
	stepCalls    int
	reflectCalls int
	lastOrgID    string
	lastRunID    string
	err          error
}

func (f *fakeExecutor) ExecuteStep(_ context.Context, orgID, runID string) error {
	f.stepCalls++
	f.lastOrgID = orgID
	f.lastRunID = runID
	return f.err
}

func (f *fakeExecutor) ExecuteReflect(_ context.Context, orgID, runID string) error {
	f.reflectCalls++
	f.lastOrgID = orgID
	f.lastRunID = runID
	return f.err
}

// fakeEventClient captures the last publish for the publisher test.
type fakeEventClient struct {
	published bool
	channel   string
	message   []byte
}

func (f *fakeEventClient) Publish(_ context.Context, channel string, message interface{}) *redis.IntCmd {
	f.published = true
	f.channel = channel
	switch typed := message.(type) {
	case []byte:
		f.message = typed
	case string:
		f.message = []byte(typed)
	}
	return redis.NewIntResult(1, nil)
}

// fakeFrontierStore is an in-memory frontierStore for the scheduler tests.
type fakeFrontierStore struct {
	zsets       map[string]map[string]float64
	expirations map[string]time.Duration
	cooldowns   map[string]time.Time
	now         func() time.Time
}

func newFakeFrontierStore() *fakeFrontierStore {
	return &fakeFrontierStore{
		zsets:       map[string]map[string]float64{},
		expirations: map[string]time.Duration{},
		cooldowns:   map[string]time.Time{},
		now:         time.Now,
	}
}

func (f *fakeFrontierStore) ZAdd(_ context.Context, key string, members ...redis.Z) *redis.IntCmd {
	if f.zsets[key] == nil {
		f.zsets[key] = map[string]float64{}
	}
	var added int64
	for _, member := range members {
		url := toString(member.Member)
		if _, ok := f.zsets[key][url]; !ok {
			added++
		}
		f.zsets[key][url] = member.Score
	}
	return redis.NewIntResult(added, nil)
}

func (f *fakeFrontierStore) ZPopMax(_ context.Context, key string, count ...int64) *redis.ZSliceCmd {
	limit := int64(1)
	if len(count) > 0 {
		limit = count[0]
	}
	type scored struct {
		url   string
		score float64
	}
	members := make([]scored, 0, len(f.zsets[key]))
	for url, score := range f.zsets[key] {
		members = append(members, scored{url: url, score: score})
	}
	sort.Slice(members, func(i, j int) bool {
		if members[i].score == members[j].score {
			return members[i].url > members[j].url
		}
		return members[i].score > members[j].score
	})
	popped := make([]redis.Z, 0, len(members))
	for index, member := range members {
		if int64(index) >= limit {
			break
		}
		popped = append(popped, redis.Z{Score: member.score, Member: member.url})
		delete(f.zsets[key], member.url)
	}
	return redis.NewZSliceCmdResult(popped, nil)
}

func (f *fakeFrontierStore) SetNX(_ context.Context, key string, _ interface{}, expiration time.Duration) *redis.BoolCmd {
	current := f.now()
	if expiresAt, ok := f.cooldowns[key]; ok && current.Before(expiresAt) {
		return redis.NewBoolResult(false, nil)
	}
	f.cooldowns[key] = current.Add(expiration)
	return redis.NewBoolResult(true, nil)
}

func (f *fakeFrontierStore) Del(_ context.Context, keys ...string) *redis.IntCmd {
	var removed int64
	for _, key := range keys {
		if _, ok := f.zsets[key]; ok {
			delete(f.zsets, key)
			removed++
		}
		delete(f.expirations, key)
	}
	return redis.NewIntResult(removed, nil)
}

func (f *fakeFrontierStore) Expire(_ context.Context, key string, expiration time.Duration) *redis.BoolCmd {
	f.expirations[key] = expiration
	return redis.NewBoolResult(true, nil)
}

// toString normalizes a ZSET member to its string URL form.
func toString(member interface{}) string {
	if text, ok := member.(string); ok {
		return text
	}
	return ""
}
