package planner

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/litellmcompat"
)

// Drift and promotion thresholds. They encode the architecture's evidence gates
// and are fixed here so the engine and the tests share one source of truth.
const (
	driftMaxErrorRate     = 0.5
	driftMaxChallengeRate = 0.4
	driftMinPagesForYield = 5
	driftConsecutiveLimit = 2
	promotionMaxChallenge = 0.2
)

// BlueprintLearner is the evidence-gated memory learner. It proposes blueprint
// config patches from measured run evidence and decides, without running any
// extra crawl, whether a candidate version may be promoted and whether an active
// blueprint has drifted after a site revision.
type BlueprintLearner struct {
	client  CompletionClient
	model   string
	breaker *TenantCircuitBreaker
	now     func() time.Time
}

// NewBlueprintLearner builds a BlueprintLearner over the shared completion client.
func NewBlueprintLearner(client CompletionClient, cfg AIPlannerConfig) *BlueprintLearner {
	breaker := cfg.Breaker
	if breaker == nil {
		breaker = NewTenantCircuitBreaker(0, 0)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &BlueprintLearner{
		client:  client,
		model:   strings.TrimSpace(cfg.Model),
		breaker: breaker,
		now:     now,
	}
}

// ProposeBlueprintPatch implements domain.MemoryLearner. It asks the model for a
// narrow, evidence-backed config patch; on any model, circuit or parse failure it
// returns an error so the engine records the failure. The pure drift and
// promotion gates below still run without the model.
func (l *BlueprintLearner) ProposeBlueprintPatch(ctx context.Context, req domain.ReflectRequest) (*domain.BlueprintPatchProposal, error) {
	if l.client == nil || l.model == "" {
		return nil, ErrPlannerUnavailable
	}
	if !l.breaker.Allow(req.OrgID, PurposeReflect) {
		return nil, ErrCircuitOpen
	}
	request := litellmcompat.CompletionRequest{
		OrgID:          req.OrgID,
		Model:          l.model,
		Messages:       BuildReflectMessages(req),
		Temperature:    float64Pointer(0.2),
		ResponseFormat: ReflectResponseFormat(),
		Metadata: plannerCallMetadata{
			orgID:   req.OrgID,
			feature: "exploration_reflect",
			runID:   req.RunID,
		},
	}
	response, err := l.client.Completion(ctx, request)
	if err != nil {
		l.breaker.RecordFailure(req.OrgID, PurposeReflect)
		return nil, err
	}
	proposal, parseErr := ParseBlueprintPatchProposal(response.Content)
	if parseErr != nil {
		l.breaker.RecordFailure(req.OrgID, PurposeReflect)
		return nil, parseErr
	}
	l.breaker.RecordSuccess(req.OrgID, PurposeReflect)
	if req.Blueprint != nil {
		proposal.BlueprintID = req.Blueprint.ID
	}
	proposal.SourceRunID = req.RunID
	proposal.EvidenceMetrics = evidenceMetricsFromRun(req.Evidence)
	proposal.Valid = true
	return proposal, nil
}

// EvaluatePromotionGate decides whether a candidate version may be auto-promoted
// to active. It requires the policy to be enabled and every evidence threshold to
// be met; the 0.2 challenge ceiling is a hard architecture rule.
func (l *BlueprintLearner) EvaluatePromotionGate(evidence domain.RunEvidence, policy domain.AutoPromotePolicy) domain.PromotionVerdict {
	verdict := domain.PromotionVerdict{}
	if !policy.Enabled {
		verdict.Reasons = append(verdict.Reasons, "auto promotion disabled")
		return verdict
	}
	blocked := false
	if evidence.ArticlesDelivered < policy.MinArticlesDelivered {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("articlesDelivered %d below minimum %d", evidence.ArticlesDelivered, policy.MinArticlesDelivered))
		blocked = true
	}
	if evidence.AvgQualityScore < policy.MinQualityScore {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("averageQualityScore %.3f below minimum %.3f", evidence.AvgQualityScore, policy.MinQualityScore))
		blocked = true
	}
	if evidence.ErrorRate > policy.MaxErrorRate {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("errorRate %.3f above maximum %.3f", evidence.ErrorRate, policy.MaxErrorRate))
		blocked = true
	}
	maxChallenge := policy.MaxChallengeRate
	if maxChallenge <= 0 {
		maxChallenge = promotionMaxChallenge
	}
	if evidence.ChallengeRate > maxChallenge {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("challengeRate %.3f above maximum %.3f", evidence.ChallengeRate, maxChallenge))
		blocked = true
	}
	verdict.Promote = !blocked
	if verdict.Promote {
		verdict.Reasons = append(verdict.Reasons, "evidence meets auto promotion gate")
	}
	return verdict
}

// EvaluateDrift implements domain.MemoryLearner. Only an active blueprint can
// drift. A run is a failure when the error rate exceeds 0.5, the challenge rate
// exceeds 0.4, or the run fetched at least five pages yet delivered no article;
// the blueprint is drifted once two consecutive runs fail. The engine then marks
// it degraded and falls back to auto discovery on the next run.
func (l *BlueprintLearner) EvaluateDrift(blueprint domain.ExplorationBlueprint, evidence domain.RunEvidence) domain.DriftVerdict {
	verdict := domain.DriftVerdict{SuggestedStatus: blueprint.Status}
	if blueprint.Status != domain.BlueprintStatusActive {
		return verdict
	}
	failed := false
	if evidence.ErrorRate > driftMaxErrorRate {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("errorRate %.3f above %.3f", evidence.ErrorRate, driftMaxErrorRate))
		failed = true
	}
	if evidence.ChallengeRate > driftMaxChallengeRate {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("challengeRate %.3f above %.3f", evidence.ChallengeRate, driftMaxChallengeRate))
		failed = true
	}
	if evidence.PagesFetched >= driftMinPagesForYield && evidence.ArticlesDelivered == 0 {
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("zero articles after %d pages", evidence.PagesFetched))
		failed = true
	}
	consecutive := blueprint.ConsecutiveFailures
	if failed {
		consecutive++
	} else {
		consecutive = 0
	}
	verdict.ConsecutiveFailures = consecutive
	if failed && consecutive >= driftConsecutiveLimit {
		verdict.Drifted = true
		verdict.SuggestedStatus = domain.BlueprintStatusDegraded
	}
	return verdict
}

// evidenceMetricsFromRun projects the run evidence onto the metrics stored on a
// candidate blueprint version.
func evidenceMetricsFromRun(evidence domain.RunEvidence) domain.EvidenceMetrics {
	return domain.EvidenceMetrics{
		RunID:               evidence.RunID,
		PagesFetched:        evidence.PagesFetched,
		ArticlesFound:       evidence.ArticlesFound,
		ArticlesDelivered:   evidence.ArticlesDelivered,
		AverageQualityScore: evidence.AvgQualityScore,
		ErrorRate:           evidence.ErrorRate,
		ChallengeRate:       evidence.ChallengeRate,
	}
}

// Compile-time proof the learner satisfies the fixed domain contract.
var _ domain.MemoryLearner = (*BlueprintLearner)(nil)
