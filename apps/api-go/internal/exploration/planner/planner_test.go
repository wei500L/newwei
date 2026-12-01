package planner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/litellmcompat"
)

// fakeCompletionClient is a deterministic CompletionClient for the planner tests.
type fakeCompletionClient struct {
	calls       int
	response    litellmcompat.CompletionResponse
	err         error
	lastRequest litellmcompat.CompletionRequest
}

func (f *fakeCompletionClient) Completion(_ context.Context, req litellmcompat.CompletionRequest) (litellmcompat.CompletionResponse, error) {
	f.calls++
	f.lastRequest = req
	if f.err != nil {
		return litellmcompat.CompletionResponse{}, f.err
	}
	return f.response, nil
}

func samplePlanRequest() domain.PlanStepRequest {
	return domain.PlanStepRequest{
		OrgID:         "org-a",
		RunID:         "run-1",
		PageURL:       "https://news.example.com/",
		Depth:         0,
		GoalPrompt:    "追踪国际突发新闻并扩展栏目",
		TopicKeywords: []string{"突发", "国际"},
		RemainingBudget: domain.BudgetRemaining{
			Pages:       10,
			LLMCalls:    5,
			Tokens:      10000,
			TimeSeconds: 120,
		},
		Digest: domain.PageDigest{
			CanonicalURL:   "https://news.example.com/",
			PlainTextChars: 300,
			LinkCount:      40,
			LinkDensity:    0.4,
			LikelyPageKind: domain.NodeKindList,
			Clusters: []domain.LinkClusterSummary{
				{
					ClusterKey:        "article|/world/{slug}",
					InferredKind:      domain.NodeKindArticle,
					TotalCount:        12,
					AvgHeuristicScore: 0.8,
					AvgFreshnessScore: 0.7,
					Samples: []domain.ClusterSample{
						{URL: "https://news.example.com/world/a", LinkText: "A", HeuristicScore: 0.8, FreshnessScore: 0.7, InferredKind: domain.NodeKindArticle},
					},
				},
				{
					ClusterKey:        "hub|/category/{slug}",
					InferredKind:      domain.NodeKindHub,
					TotalCount:        5,
					AvgHeuristicScore: 0.5,
					AvgFreshnessScore: 0.4,
				},
			},
		},
	}
}

const validPlanJSON = `{"strategyAction":"focus_articles","decisionReason":"world cluster leads","confidence":0.82,"clusters":[{"clusterKey":"article|/world/{slug}","action":"focus_articles","inferredKind":"article","priority":0.8,"selectedUrls":["https://news.example.com/world/a","javascript:alert(1)"],"reason":"high score","confidence":1.4}]}`

// TestPlanStepUsesAIPlanner covers the normal AI planning path: strongly typed
// decision, confidence clamped to 1, non-http selected URLs dropped, token/model
// and latency propagated from the gateway response.
func TestPlanStepUsesAIPlanner(t *testing.T) {
	client := &fakeCompletionClient{response: litellmcompat.CompletionResponse{
		Content:   validPlanJSON,
		Model:     "gpt-test",
		Usage:     litellmcompat.Usage{TotalTokens: float64Pointer(321)},
		LatencyMS: float64Pointer(42),
	}}
	planner := NewAIPlanner(client, AIPlannerConfig{Model: "gpt-test"})

	decision, err := planner.PlanStep(context.Background(), samplePlanRequest())
	if err != nil {
		t.Fatalf("PlanStep returned error: %v", err)
	}
	if decision.DecisionSource != domain.DecisionSourceAIPlanner {
		t.Fatalf("DecisionSource = %q, want ai_planner", decision.DecisionSource)
	}
	if decision.StrategyAction != domain.StrategyActionFocusArticles {
		t.Fatalf("StrategyAction = %q, want focus_articles", decision.StrategyAction)
	}
	if decision.TokensUsed != 321 {
		t.Fatalf("TokensUsed = %d, want 321", decision.TokensUsed)
	}
	if decision.Model != "gpt-test" {
		t.Fatalf("Model = %q, want gpt-test", decision.Model)
	}
	if decision.LatencyMs != 42 {
		t.Fatalf("LatencyMs = %d, want 42", decision.LatencyMs)
	}
	if len(decision.ClusterDecisions) != 1 {
		t.Fatalf("ClusterDecisions = %d, want 1", len(decision.ClusterDecisions))
	}
	cluster := decision.ClusterDecisions[0]
	if cluster.Confidence != 1 {
		t.Fatalf("cluster confidence = %v, want clamped 1", cluster.Confidence)
	}
	if len(cluster.SelectedURLs) != 1 || cluster.SelectedURLs[0] != "https://news.example.com/world/a" {
		t.Fatalf("SelectedURLs = %v, want only the https URL", cluster.SelectedURLs)
	}
	if client.calls != 1 {
		t.Fatalf("client.calls = %d, want 1", client.calls)
	}
}

// TestPlanStepFallsBackOnCorruptJSON covers a malformed model response: the
// planner degrades to the heuristic with no error returned to the engine.
func TestPlanStepFallsBackOnCorruptJSON(t *testing.T) {
	client := &fakeCompletionClient{response: litellmcompat.CompletionResponse{Content: "this is not json"}}
	planner := NewAIPlanner(client, AIPlannerConfig{Model: "gpt-test"})

	decision, err := planner.PlanStep(context.Background(), samplePlanRequest())
	if err != nil {
		t.Fatalf("PlanStep returned error: %v", err)
	}
	if decision.DecisionSource != domain.DecisionSourceHeuristicFallback {
		t.Fatalf("DecisionSource = %q, want heuristic_fallback", decision.DecisionSource)
	}
	if decision.StrategyAction != domain.StrategyActionFocusArticles {
		t.Fatalf("fallback StrategyAction = %q, want focus_articles", decision.StrategyAction)
	}
}

// TestPlanStepSkipsModelWhenBudgetExhausted verifies the entry guard never calls
// the model when the remaining token or LLM-call budget is zero.
func TestPlanStepSkipsModelWhenBudgetExhausted(t *testing.T) {
	client := &fakeCompletionClient{response: litellmcompat.CompletionResponse{Content: validPlanJSON}}
	planner := NewAIPlanner(client, AIPlannerConfig{Model: "gpt-test"})

	request := samplePlanRequest()
	request.RemainingBudget.LLMCalls = 0

	decision, err := planner.PlanStep(context.Background(), request)
	if err != nil {
		t.Fatalf("PlanStep returned error: %v", err)
	}
	if decision.DecisionSource != domain.DecisionSourceHeuristicFallback {
		t.Fatalf("DecisionSource = %q, want heuristic_fallback", decision.DecisionSource)
	}
	if client.calls != 0 {
		t.Fatalf("client.calls = %d, want 0 (budget guard)", client.calls)
	}
}

// TestPlanStepSkipsModelWhenUnconfigured covers an empty planner model.
func TestPlanStepSkipsModelWhenUnconfigured(t *testing.T) {
	client := &fakeCompletionClient{response: litellmcompat.CompletionResponse{Content: validPlanJSON}}
	planner := NewAIPlanner(client, AIPlannerConfig{})

	decision, err := planner.PlanStep(context.Background(), samplePlanRequest())
	if err != nil {
		t.Fatalf("PlanStep returned error: %v", err)
	}
	if decision.DecisionSource != domain.DecisionSourceHeuristicFallback {
		t.Fatalf("DecisionSource = %q, want heuristic_fallback", decision.DecisionSource)
	}
	if client.calls != 0 {
		t.Fatalf("client.calls = %d, want 0 (no model)", client.calls)
	}
}

// TestCircuitIsolatesTenants verifies a tripped org-a plan circuit does not block
// org-b and stops calling the model for org-a.
func TestCircuitIsolatesTenants(t *testing.T) {
	client := &fakeCompletionClient{err: errors.New("gateway down")}
	planner := NewAIPlanner(client, AIPlannerConfig{Model: "gpt-test"})

	requestA := samplePlanRequest()
	for index := 0; index < 3; index++ {
		decision, err := planner.PlanStep(context.Background(), requestA)
		if err != nil {
			t.Fatalf("PlanStep returned error: %v", err)
		}
		if decision.DecisionSource != domain.DecisionSourceHeuristicFallback {
			t.Fatalf("decision source = %q, want heuristic_fallback", decision.DecisionSource)
		}
	}
	if client.calls != 3 {
		t.Fatalf("client.calls = %d, want 3", client.calls)
	}

	// org-a is now open: no further model call.
	if _, err := planner.PlanStep(context.Background(), requestA); err != nil {
		t.Fatalf("PlanStep returned error: %v", err)
	}
	if client.calls != 3 {
		t.Fatalf("client.calls = %d, want 3 (org-a circuit should short-circuit)", client.calls)
	}

	// org-b is isolated and still reaches the model.
	requestB := samplePlanRequest()
	requestB.OrgID = "org-b"
	if _, err := planner.PlanStep(context.Background(), requestB); err != nil {
		t.Fatalf("PlanStep returned error: %v", err)
	}
	if client.calls != 4 {
		t.Fatalf("client.calls = %d, want 4 (org-b isolated)", client.calls)
	}
}

// TestCircuitHalfOpenRecovery verifies an open bucket recovers after the
// cool-down and closes on success.
func TestCircuitHalfOpenRecovery(t *testing.T) {
	clock := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	breaker := NewTenantCircuitBreaker(3, 2*time.Minute)
	breaker.Now = func() time.Time { return clock }

	for index := 0; index < 3; index++ {
		breaker.RecordFailure("org-a", PurposePlan)
	}
	if breaker.Allow("org-a", PurposePlan) {
		t.Fatal("org-a plan bucket should be open")
	}
	if !breaker.Allow("org-b", PurposePlan) {
		t.Fatal("org-b plan bucket should stay closed")
	}

	clock = clock.Add(2*time.Minute + time.Second)
	if !breaker.Allow("org-a", PurposePlan) {
		t.Fatal("org-a should allow a half-open probe after cooldown")
	}
	breaker.RecordSuccess("org-a", PurposePlan)
	if !breaker.Allow("org-a", PurposePlan) {
		t.Fatal("org-a should stay closed after success")
	}
	if breaker.FailureCount("org-a", PurposePlan) != 0 {
		t.Fatal("org-a failure streak should reset after success")
	}
}

// TestParsePlanDecisionRejectsUnknownEnum proves an unknown strategy action is a
// parse failure so the caller trips its circuit.
func TestParsePlanDecisionRejectsUnknownEnum(t *testing.T) {
	_, err := ParsePlanDecision(`{"strategyAction":"bogus","decisionReason":"x","confidence":0.2,"clusters":[]}`)
	if !errors.Is(err, ErrInvalidPlanResponse) {
		t.Fatalf("err = %v, want ErrInvalidPlanResponse", err)
	}
}

// TestParsePlanDecisionStripsCodeFence proves a fenced JSON body still parses.
func TestParsePlanDecisionStripsCodeFence(t *testing.T) {
	fenced := "```json\n" + validPlanJSON + "\n```"
	decision, err := ParsePlanDecision(fenced)
	if err != nil {
		t.Fatalf("ParsePlanDecision returned error: %v", err)
	}
	if decision.DecisionSource != domain.DecisionSourceAIPlanner {
		t.Fatalf("DecisionSource = %q, want ai_planner", decision.DecisionSource)
	}
}

// TestParseBlueprintPatchRejectsUnsafeConfig rejects a patch smuggling an auth
// header and one smuggling executable JS into a structural pattern.
func TestParseBlueprintPatchRejectsUnsafeConfig(t *testing.T) {
	cases := []string{
		`{"rationale":"x","confidence":0.5,"config":{"matchHost":"news.example.com","fetch":{"userAgent":"Authorization: Bearer abc"}}}`,
		`{"rationale":"x","confidence":0.5,"config":{"matchHost":"news.example.com","structure":{"articlePatterns":["javascript:alert(1)"]}}}`,
		`{"rationale":"x","confidence":0.5,"config":{"matchHost":"news.example.com","structure":{"hubPatterns":["/x\nevil"]}}}`,
	}
	for index, content := range cases {
		_, err := ParseBlueprintPatchProposal(content)
		if !errors.Is(err, ErrUnsafeBlueprintPatch) {
			t.Fatalf("case %d: err = %v, want ErrUnsafeBlueprintPatch", index, err)
		}
	}
}

// TestParseBlueprintPatchAcceptsValidConfig proves a legitimate typed patch is
// accepted with its structure patterns intact.
func TestParseBlueprintPatchAcceptsValidConfig(t *testing.T) {
	content := `{"rationale":"rank article cluster","confidence":0.7,"diffSummary":{"addedPatterns":["/world/{slug}"],"changedFields":["structure.articlePatterns"]},"config":{"matchHost":"news.example.com","structure":{"articlePatterns":["/world/\\d{4}/"]},"autoPromote":{"enabled":true,"minDeliveredArticles":3,"minAverageQualityScore":0.6,"maxErrorRate":0.3}}}`
	proposal, err := ParseBlueprintPatchProposal(content)
	if err != nil {
		t.Fatalf("ParseBlueprintPatchProposal returned error: %v", err)
	}
	if !proposal.Valid {
		t.Fatal("proposal should be valid")
	}
	if proposal.Config.MatchHost != "news.example.com" {
		t.Fatalf("MatchHost = %q", proposal.Config.MatchHost)
	}
	if len(proposal.Config.Structure.ArticlePatterns) != 1 {
		t.Fatalf("ArticlePatterns = %v, want one pattern", proposal.Config.Structure.ArticlePatterns)
	}
	if len(proposal.DiffSummary.ChangedFields) != 1 {
		t.Fatalf("DiffSummary.ChangedFields = %v", proposal.DiffSummary.ChangedFields)
	}
}

// TestEvaluatePromotionGateRejectsLowQuality proves the gate blocks a candidate
// that misses the delivered-article or quality threshold.
func TestEvaluatePromotionGateRejectsLowQuality(t *testing.T) {
	learner := NewBlueprintLearner(nil, AIPlannerConfig{})
	policy := domain.AutoPromotePolicy{
		Enabled:              true,
		MinArticlesDelivered: 3,
		MinQualityScore:      0.6,
		MaxErrorRate:         0.3,
		MaxChallengeRate:     0.2,
	}

	good := domain.RunEvidence{ArticlesDelivered: 4, AvgQualityScore: 0.7, ErrorRate: 0.1, ChallengeRate: 0.05}
	if verdict := learner.EvaluatePromotionGate(good, policy); !verdict.Promote {
		t.Fatalf("good evidence should promote, reasons=%v", verdict.Reasons)
	}

	lowQuality := domain.RunEvidence{ArticlesDelivered: 1, AvgQualityScore: 0.4, ErrorRate: 0.1, ChallengeRate: 0.05}
	if verdict := learner.EvaluatePromotionGate(lowQuality, policy); verdict.Promote {
		t.Fatalf("low-quality evidence must not promote, reasons=%v", verdict.Reasons)
	}

	disabled := policy
	disabled.Enabled = false
	if verdict := learner.EvaluatePromotionGate(good, disabled); verdict.Promote {
		t.Fatal("disabled policy must not promote")
	}
}

// TestEvaluateDriftAfterTwoZeroYieldRuns proves a single zero-yield run is only
// counted, and the second consecutive one triggers degradation.
func TestEvaluateDriftAfterTwoZeroYieldRuns(t *testing.T) {
	learner := NewBlueprintLearner(nil, AIPlannerConfig{})
	blueprint := domain.ExplorationBlueprint{Status: domain.BlueprintStatusActive}
	evidence := domain.RunEvidence{PagesFetched: 8, ArticlesDelivered: 0}

	first := learner.EvaluateDrift(blueprint, evidence)
	if first.Drifted {
		t.Fatalf("first zero-yield run must not drift: %v", first.Reasons)
	}
	if first.ConsecutiveFailures != 1 {
		t.Fatalf("ConsecutiveFailures = %d, want 1", first.ConsecutiveFailures)
	}

	blueprint.ConsecutiveFailures = first.ConsecutiveFailures
	second := learner.EvaluateDrift(blueprint, evidence)
	if !second.Drifted {
		t.Fatalf("second consecutive zero-yield run must drift: %v", second.Reasons)
	}
	if second.SuggestedStatus != domain.BlueprintStatusDegraded {
		t.Fatalf("SuggestedStatus = %q, want degraded", second.SuggestedStatus)
	}

	candidate := domain.ExplorationBlueprint{Status: domain.BlueprintStatusCandidate}
	if verdict := learner.EvaluateDrift(candidate, evidence); verdict.Drifted {
		t.Fatal("a non-active blueprint must never drift")
	}
}

// TestProposeBlueprintPatchUsesModel covers the reflection model path.
func TestProposeBlueprintPatchUsesModel(t *testing.T) {
	content := `{"rationale":"tighten article patterns","confidence":0.66,"config":{"matchHost":"news.example.com","structure":{"articlePatterns":["/world/\\d{4}/"]}}}`
	client := &fakeCompletionClient{response: litellmcompat.CompletionResponse{Content: content}}
	learner := NewBlueprintLearner(client, AIPlannerConfig{Model: "gpt-test"})

	request := domain.ReflectRequest{
		OrgID:         "org-a",
		RunID:         "run-1",
		Blueprint:     &domain.ExplorationBlueprint{ID: "bp-1", MatchHost: "news.example.com"},
		Evidence:      domain.RunEvidence{RunID: "run-1", PagesFetched: 10, ArticlesDelivered: 4, AvgQualityScore: 0.7},
		CurrentConfig: domain.DefaultBlueprintConfig("news.example.com"),
	}
	proposal, err := learner.ProposeBlueprintPatch(context.Background(), request)
	if err != nil {
		t.Fatalf("ProposeBlueprintPatch returned error: %v", err)
	}
	if proposal.BlueprintID != "bp-1" || proposal.SourceRunID != "run-1" {
		t.Fatalf("proposal identity = %q/%q", proposal.BlueprintID, proposal.SourceRunID)
	}
	if proposal.EvidenceMetrics.ArticlesDelivered != 4 {
		t.Fatalf("EvidenceMetrics.ArticlesDelivered = %d, want 4", proposal.EvidenceMetrics.ArticlesDelivered)
	}
	if !proposal.Valid {
		t.Fatal("proposal should be valid")
	}
}
