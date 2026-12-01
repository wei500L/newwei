package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis key layout and scoring weights for the priority frontier. Every key
// embeds the orgId segment so tenants can never read or pop each other's
// frontier or cooldown state.
const (
	frontierKeyPrefix     = "exploration:frontier:"
	hostCooldownKeyPrefix = "exploration:host-cooldown:"
	// frontierTTL bounds how long an idle run's ZSET lingers; the frontier is
	// short-lived working state, not durable storage.
	frontierTTL = 24 * time.Hour
	// priorityWeight and freshnessWeight fold the two scores the planner assigns
	// into the single ZSET score (priority*0.7 + freshness*0.3).
	priorityWeight  = 0.7
	freshnessWeight = 0.3
)

// frontierStore is the minimal Redis surface RedisFrontierScheduler needs. Keeping
// it small lets the scheduler be unit-tested with an in-memory fake while the
// production *redis.Client satisfies it directly.
type frontierStore interface {
	ZAdd(ctx context.Context, key string, members ...redis.Z) *redis.IntCmd
	ZPopMax(ctx context.Context, key string, count ...int64) *redis.ZSliceCmd
	SetNX(ctx context.Context, key string, value interface{}, expiration time.Duration) *redis.BoolCmd
	Del(ctx context.Context, keys ...string) *redis.IntCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
}

// ensure the concrete client is wire-compatible with the scheduler's needs.
var _ frontierStore = (*redis.Client)(nil)

// RedisFrontierScheduler is the Redis ZSET priority frontier and same-host
// politeness cooldown. Concurrent step workers push candidates, atomically pop
// the highest-scoring URLs, and gate per-host fetches so one site is not hammered
// by parallel workers.
type RedisFrontierScheduler struct {
	store frontierStore
	ttl   time.Duration
}

// NewRedisFrontierScheduler binds the scheduler to the shared Redis client.
func NewRedisFrontierScheduler(client *redis.Client) *RedisFrontierScheduler {
	return &RedisFrontierScheduler{store: client, ttl: frontierTTL}
}

// frontierKey is the per-(org,run) ZSET key.
func frontierKey(orgID, runID string) string {
	return frontierKeyPrefix + orgID + ":" + runID
}

// hostCooldownKey is the per-(org,host) cooldown key.
func hostCooldownKey(orgID, host string) string {
	return hostCooldownKeyPrefix + orgID + ":" + host
}

// PushCandidates batch-writes frontier entries into the run's ZSET, scoring each
// by priorityScore*0.7 + freshnessScore*0.3, and refreshes the 24h TTL. Empty
// URLs are ignored; an empty batch is a no-op.
func (s *RedisFrontierScheduler) PushCandidates(ctx context.Context, orgID, runID string, items []FrontierEntry) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("explorationqueue: frontier scheduler is not configured")
	}
	members := make([]redis.Z, 0, len(items))
	for _, item := range items {
		if item.URL == "" {
			continue
		}
		members = append(members, redis.Z{
			Score:  priorityWeight*item.PriorityScore + freshnessWeight*item.FreshnessScore,
			Member: item.URL,
		})
	}
	if len(members) == 0 {
		return nil
	}
	key := frontierKey(orgID, runID)
	if err := s.store.ZAdd(ctx, key, members...).Err(); err != nil {
		return fmt.Errorf("explorationqueue: push frontier candidates: %w", err)
	}
	if err := s.store.Expire(ctx, key, s.ttlOf()).Err(); err != nil {
		return fmt.Errorf("explorationqueue: refresh frontier ttl: %w", err)
	}
	return nil
}

// PopTop atomically removes and returns up to limit URLs with the highest scores
// via ZPOPMAX. Using one atomic command means two concurrent workers can never
// claim the same frontier node.
func (s *RedisFrontierScheduler) PopTop(ctx context.Context, orgID, runID string, limit int) ([]string, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("explorationqueue: frontier scheduler is not configured")
	}
	if limit <= 0 {
		return nil, nil
	}
	items, err := s.store.ZPopMax(ctx, frontierKey(orgID, runID), int64(limit)).Result()
	if err != nil {
		return nil, fmt.Errorf("explorationqueue: pop frontier: %w", err)
	}
	urls := make([]string, 0, len(items))
	for _, item := range items {
		if url, ok := item.Member.(string); ok && url != "" {
			urls = append(urls, url)
		}
	}
	return urls, nil
}

// AcquireHostCooldown enforces the same-site politeness gap. It sets the
// per-(org,host) key with SET NX PX only when no cooldown is active, returning
// true when the caller may fetch the host now and false when it must wait out the
// remaining minGap.
func (s *RedisFrontierScheduler) AcquireHostCooldown(ctx context.Context, orgID, host string, minGap time.Duration) (bool, error) {
	if s == nil || s.store == nil {
		return false, fmt.Errorf("explorationqueue: frontier scheduler is not configured")
	}
	if host == "" || minGap <= 0 {
		return true, nil
	}
	acquired, err := s.store.SetNX(ctx, hostCooldownKey(orgID, host), "1", minGap).Result()
	if err != nil {
		return false, fmt.Errorf("explorationqueue: acquire host cooldown: %w", err)
	}
	return acquired, nil
}

// ClearRun deletes the run's frontier ZSET. Host cooldowns are keyed per host and
// expire on their own PX timer, so they are not removed here.
func (s *RedisFrontierScheduler) ClearRun(ctx context.Context, orgID, runID string) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("explorationqueue: frontier scheduler is not configured")
	}
	if err := s.store.Del(ctx, frontierKey(orgID, runID)).Err(); err != nil {
		return fmt.Errorf("explorationqueue: clear frontier: %w", err)
	}
	return nil
}

// ttlOf returns the frontier TTL, falling back to the default for a zero value.
func (s *RedisFrontierScheduler) ttlOf() time.Duration {
	if s.ttl > 0 {
		return s.ttl
	}
	return frontierTTL
}
