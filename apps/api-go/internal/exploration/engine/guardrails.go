package engine

// guardrails.go holds the budget/saturation/anti-bot guardrails the unified
// engine consults before and after each step. It is deliberately free of the
// store, network and legacy crawl packages: it only reads an
// ExplorationRun snapshot and a BatchStats aggregate so it stays deterministic
// and table-testable.
//
// Ownership: this file owns the pre-step budget accounting (pages, LLM calls,
// tokens, wall-clock time, consecutive zero-yield saturation) and the post-batch
// anti-bot throttle that converts a burst of challenge pages into a backoff
// delay or an early stop, so a site's anti-bot wall never burns the proxy/browser
// budget.

import (
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// GuardrailEvaluator implements the pre-step and post-batch guardrail checks.
// The zero value is not useful; build it with NewGuardrailEvaluator so the
// anti-bot thresholds carry the tuned defaults.
type GuardrailEvaluator struct {
	// ChallengeRatioThreshold is the challenge-page ratio (challenges / fetched)
	// at or above which a whole batch is treated as an anti-bot wall.
	ChallengeRatioThreshold float64
	// ChallengeRatioMinFetched gates the ratio rule so a single challenge page in
	// a one-page batch is handled by the consecutive rule instead of the ratio.
	ChallengeRatioMinFetched int
	// ConsecutiveChallengeLimit is the count of back-to-back challenge pages that
	// aborts the batch immediately.
	ConsecutiveChallengeLimit int
	// ChallengeBackoff is the per-challenge delay added to the next run tick when
	// a single challenge is seen but the wall is not yet fatal.
	ChallengeBackoff time.Duration
}

// NewGuardrailEvaluator returns the tuned evaluator: a batch where at least 60%
// of three-or-more fetched pages are challenges, or two consecutive challenge
// pages, stops; a single challenge adds a per-challenge backoff delay.
func NewGuardrailEvaluator() *GuardrailEvaluator {
	return &GuardrailEvaluator{
		ChallengeRatioThreshold:   0.6,
		ChallengeRatioMinFetched:  3,
		ConsecutiveChallengeLimit: 2,
		ChallengeBackoff:          3 * time.Second,
	}
}

// CheckBeforeStep reports whether the run must stop before claiming more work.
// It reads the live budget ledger (pages, LLM calls, tokens), the wall-clock
// elapsed since the run started, and the consecutive zero-yield batch counter.
// The reason is a stable lower_snake key: max_pages, max_llm_calls, max_tokens,
// time_budget or saturated_zero_yield.
func (g *GuardrailEvaluator) CheckBeforeStep(run *domain.ExplorationRun, now time.Time) (bool, string) {
	if run == nil {
		return false, ""
	}
	guardrails := run.Guardrails
	usage := run.BudgetUsage

	elapsed := usage.ElapsedSeconds
	if run.StartedAt != nil {
		live := int(now.Sub(*run.StartedAt).Seconds())
		if live > elapsed {
			elapsed = live
		}
	}

	if guardrails.MaxPages > 0 && usage.PagesFetched >= guardrails.MaxPages {
		return true, "max_pages"
	}
	if guardrails.MaxLLMCalls > 0 && usage.LLMCallsUsed >= guardrails.MaxLLMCalls {
		return true, "max_llm_calls"
	}
	if guardrails.MaxTokens > 0 && usage.TokensUsed >= guardrails.MaxTokens {
		return true, "max_tokens"
	}
	if guardrails.TimeBudgetSeconds > 0 && elapsed >= guardrails.TimeBudgetSeconds {
		return true, "time_budget"
	}
	if guardrails.MaxZeroYieldBatches > 0 && usage.ZeroYieldBatches >= guardrails.MaxZeroYieldBatches {
		return true, "saturated_zero_yield"
	}
	return false, ""
}

// BatchStats is the per-batch outcome the anti-bot check consumes. Fetched counts
// every claimed page that reached the fetcher (challenge pages included);
// Challenges counts the challenge pages in this batch; ConsecutiveChallenges is
// the run of challenge pages ending at this batch.
type BatchStats struct {
	Fetched               int
	Challenges            int
	Articles              int
	Failed                int
	ConsecutiveChallenges int
}

// CheckAfterBatch inspects a finished batch for an anti-bot wall. It returns
// stop=true with a reason when the wall is fatal, otherwise a delay to apply to
// the next run tick (backoff_challenge) and stop=false.
func (g *GuardrailEvaluator) CheckAfterBatch(stats BatchStats, guardrails domain.BudgetGuardrails) (bool, string, time.Duration) {
	if stats.Fetched <= 0 {
		return false, "", 0
	}
	if g.ConsecutiveChallengeLimit > 0 && stats.ConsecutiveChallenges >= g.ConsecutiveChallengeLimit {
		return true, "challenge_backoff_abort", 0
	}
	minFetched := g.ChallengeRatioMinFetched
	if minFetched <= 0 {
		minFetched = 1
	}
	if stats.Fetched >= minFetched && g.ChallengeRatioThreshold > 0 {
		ratio := float64(stats.Challenges) / float64(stats.Fetched)
		if ratio >= g.ChallengeRatioThreshold {
			return true, "challenge_rate_high", 0
		}
	}
	if stats.ConsecutiveChallenges > 0 && g.ChallengeBackoff > 0 {
		return false, "backoff_challenge", time.Duration(stats.ConsecutiveChallenges) * g.ChallengeBackoff
	}
	return false, "", 0
}
