package planner

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/litellmcompat"
)

// CompletionClient is the small slice of the shared LiteLLM client the planner
// needs. The production *litellmcompat.Client satisfies it directly; tests inject
// a fake so no real gateway is required.
type CompletionClient interface {
	Completion(ctx context.Context, req litellmcompat.CompletionRequest) (litellmcompat.CompletionResponse, error)
}

// AIPlannerConfig wires one AIPlanner. Model is the configured completion model;
// an empty Model makes the planner degrade deterministically. Breaker defaults to
// a standard tenant breaker and Now to time.Now.
type AIPlannerConfig struct {
	Model   string
	Breaker *TenantCircuitBreaker
	Now     func() time.Time
}

// AIPlanner is the context-aware planning officer. It turns a PageDigest into a
// strongly typed PlanDecision, and falls back to a bilingual heuristic when the
// model, budget or tenant circuit is unavailable.
type AIPlanner struct {
	client  CompletionClient
	model   string
	breaker *TenantCircuitBreaker
	now     func() time.Time
}

// NewAIPlanner builds an AIPlanner over the shared completion client.
func NewAIPlanner(client CompletionClient, cfg AIPlannerConfig) *AIPlanner {
	breaker := cfg.Breaker
	if breaker == nil {
		breaker = NewTenantCircuitBreaker(0, 0)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &AIPlanner{
		client:  client,
		model:   strings.TrimSpace(cfg.Model),
		breaker: breaker,
		now:     now,
	}
}

// PlanStep implements domain.Planner. It always returns a usable decision: any
// model, budget or circuit failure degrades to the deterministic heuristic
// fallback instead of returning an error to the engine.
func (p *AIPlanner) PlanStep(ctx context.Context, req domain.PlanStepRequest) (*domain.PlanDecision, error) {
	started := p.now()
	if p.client == nil {
		return p.fallback(req, "completion client unavailable", started), nil
	}
	if p.model == "" {
		return p.fallback(req, "planning model not configured", started), nil
	}
	if req.RemainingBudget.LLMCalls <= 0 {
		return p.fallback(req, "llm call budget exhausted", started), nil
	}
	if req.RemainingBudget.Tokens <= 0 {
		return p.fallback(req, "token budget exhausted", started), nil
	}
	if !p.breaker.Allow(req.OrgID, PurposePlan) {
		return p.fallback(req, "tenant plan circuit open", started), nil
	}

	request := litellmcompat.CompletionRequest{
		OrgID:          req.OrgID,
		Model:          p.model,
		Messages:       BuildPlanMessages(req),
		Temperature:    float64Pointer(0.1),
		ResponseFormat: PlanResponseFormat(),
		Metadata: plannerCallMetadata{
			orgID:   req.OrgID,
			feature: "exploration_planner",
			runID:   req.RunID,
			nodeID:  stringPointerValue(req.NodeID),
		},
	}
	response, err := p.client.Completion(ctx, request)
	if err != nil {
		p.breaker.RecordFailure(req.OrgID, PurposePlan)
		return p.fallback(req, "planning model call failed: "+err.Error(), started), nil
	}
	decision, parseErr := ParsePlanDecision(response.Content)
	if parseErr != nil {
		p.breaker.RecordFailure(req.OrgID, PurposePlan)
		return p.fallback(req, "planning response unparseable: "+parseErr.Error(), started), nil
	}
	p.breaker.RecordSuccess(req.OrgID, PurposePlan)
	decision.TokensUsed = tokenCount(response.Usage)
	decision.Model = response.Model
	decision.LatencyMs = latencyMilliseconds(started, p.now(), response.LatencyMS)
	return decision, nil
}

// fallback builds the deterministic heuristic decision and stamps the model and
// latency so the step record is complete.
func (p *AIPlanner) fallback(req domain.PlanStepRequest, reason string, started time.Time) *domain.PlanDecision {
	decision := fallbackPlanFromDigest(req, reason)
	decision.Model = "heuristic"
	decision.LatencyMs = int(p.now().Sub(started) / time.Millisecond)
	return decision
}

// fallbackMinScore is the cluster combined-score floor below which the heuristic
// stops expanding a cluster.
const fallbackMinScore = 0.2

// fallbackMaxURLsPerCluster bounds the sample URLs the heuristic selects.
const fallbackMaxURLsPerCluster = 3

// fallbackPlanFromDigest is the deterministic bilingual heuristic used whenever
// the model path is unavailable. It ranks clusters by the extract-built
// heuristic and freshness scores, focuses article clusters and expands hub/list
// clusters, and backs off on a detected anti-bot challenge.
func fallbackPlanFromDigest(req domain.PlanStepRequest, reason string) *domain.PlanDecision {
	decision := &domain.PlanDecision{
		DecisionSource: domain.DecisionSourceHeuristicFallback,
		DecisionReason: reason,
	}
	if req.Digest.ChallengeDetected {
		decision.StrategyAction = domain.StrategyActionBackoffChallenge
		decision.Confidence = 0.9
		return decision
	}

	type scoredCluster struct {
		cluster domain.LinkClusterSummary
		score   float64
	}
	ordered := make([]scoredCluster, 0, len(req.Digest.Clusters))
	for _, cluster := range req.Digest.Clusters {
		ordered = append(ordered, scoredCluster{
			cluster: cluster,
			score:   0.7*cluster.AvgHeuristicScore + 0.3*cluster.AvgFreshnessScore,
		})
	}
	sort.SliceStable(ordered, func(left, right int) bool {
		if ordered[left].score != ordered[right].score {
			return ordered[left].score > ordered[right].score
		}
		return ordered[left].cluster.ClusterKey < ordered[right].cluster.ClusterKey
	})

	hasArticle := false
	hasHub := false
	for _, item := range ordered {
		if item.score < fallbackMinScore {
			continue
		}
		action := domain.DecisionActionExpandHubs
		switch item.cluster.InferredKind {
		case domain.NodeKindArticle:
			action = domain.DecisionActionFocusArticle
			hasArticle = true
		case domain.NodeKindHub, domain.NodeKindList:
			hasHub = true
		}
		decision.ClusterDecisions = append(decision.ClusterDecisions, domain.ClusterDecision{
			ClusterKey:   item.cluster.ClusterKey,
			Action:       action,
			InferredKind: item.cluster.InferredKind,
			Priority:     clamp01(item.score),
			SelectedURLs: sampleURLs(item.cluster.Samples, fallbackMaxURLsPerCluster),
			Reason:       "heuristic cluster score",
			Confidence:   clamp01(item.score),
		})
	}

	switch {
	case len(decision.ClusterDecisions) == 0:
		decision.StrategyAction = domain.StrategyActionStopSaturated
		decision.Confidence = 0.5
	case hasArticle:
		decision.StrategyAction = domain.StrategyActionFocusArticles
		decision.Confidence = 0.6
	case hasHub:
		decision.StrategyAction = domain.StrategyActionExpandHubs
		decision.Confidence = 0.55
	default:
		decision.StrategyAction = domain.StrategyActionContinue
		decision.Confidence = 0.4
	}
	return decision
}

// sampleURLs returns up to limit non-empty sample URLs, deduplicated.
func sampleURLs(samples []domain.ClusterSample, limit int) []string {
	if len(samples) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(samples))
	result := make([]string, 0, limit)
	for _, sample := range samples {
		url := strings.TrimSpace(sample.URL)
		if url == "" {
			continue
		}
		if _, ok := seen[url]; ok {
			continue
		}
		seen[url] = struct{}{}
		result = append(result, url)
		if len(result) >= limit {
			break
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// float64Pointer returns a pointer to value for the optional request fields.
func float64Pointer(value float64) *float64 {
	return &value
}

// stringPointerValue dereferences an optional string pointer into a plain string.
func stringPointerValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// tokenCount reads the reported total tokens, falling back to the prompt plus
// completion split when the gateway omits the total.
func tokenCount(usage litellmcompat.Usage) int {
	if usage.TotalTokens != nil {
		return int(*usage.TotalTokens)
	}
	total := 0
	if usage.PromptTokens != nil {
		total += int(*usage.PromptTokens)
	}
	if usage.CompletionTokens != nil {
		total += int(*usage.CompletionTokens)
	}
	return total
}

// latencyMilliseconds prefers the gateway-reported latency and otherwise measures
// the call locally.
func latencyMilliseconds(started, finished time.Time, reported *float64) int {
	if reported != nil {
		return int(*reported)
	}
	return int(finished.Sub(started) / time.Millisecond)
}

// Compile-time proof the planner satisfies the fixed domain contract.
var _ domain.Planner = (*AIPlanner)(nil)
