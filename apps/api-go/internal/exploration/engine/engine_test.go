package engine

// engine_test.go exercises the unified state machine with fake dependencies. It
// pins the behaviours the task requires: dry_run and production share one engine
// (dry_run never touches real ingestion), auto-ingest delivers articles, an
// exhausted budget ends in budget_exhausted, consecutive zero-yield batches stop
// with saturated_zero_yield, paused/canceled runs stop without enqueuing, and a
// degraded blueprint falls back to auto seed discovery.

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/crawlmetadata"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// ---------------------------------------------------------------------------
// fake store

type fakeStore struct {
	mu                sync.Mutex
	runs              map[string]*domain.ExplorationRun
	nodes             map[string]*domain.ExplorationNode
	nodeOrder         []string
	steps             []*domain.ExplorationStep
	blueprints        map[string]*domain.ExplorationBlueprint
	blueprintVersions []*domain.ExplorationBlueprintVersion
	seq               int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		runs:       map[string]*domain.ExplorationRun{},
		nodes:      map[string]*domain.ExplorationNode{},
		blueprints: map[string]*domain.ExplorationBlueprint{},
	}
}

func (s *fakeStore) nextID(prefix string) string {
	s.seq++
	return prefix + string(rune('a'+s.seq%26)) + time.Now().Format("150405.000000")
}

func (s *fakeStore) CreateRun(ctx context.Context, run *domain.ExplorationRun) (*domain.ExplorationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.ID == "" {
		run.ID = s.nextID("run")
	}
	now := time.Now().UTC()
	run.CreatedAt = now
	run.UpdatedAt = now
	s.runs[run.ID] = run
	return run, nil
}

func (s *fakeStore) GetRun(ctx context.Context, orgID, id string) (*domain.ExplorationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[id]
	if !ok || run.OrgID != orgID {
		return nil, domain.NotFoundError("exploration run")
	}
	return run, nil
}

func (s *fakeStore) TransitionRunStatus(ctx context.Context, orgID, id string, from, to domain.RunStatus, stopReason *string) (*domain.ExplorationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[id]
	if !ok || run.OrgID != orgID {
		return nil, domain.NotFoundError("exploration run")
	}
	if run.Status != from {
		return nil, domain.StateConflict("run is not in the expected state")
	}
	run.Status = to
	if stopReason != nil {
		run.StopReason = stopReason
	}
	now := time.Now().UTC()
	if to == domain.RunStatusPlanning || to == domain.RunStatusExploring {
		if run.StartedAt == nil {
			run.StartedAt = &now
		}
	}
	if to.IsTerminal() {
		run.FinishedAt = &now
	}
	run.UpdatedAt = now
	return run, nil
}

func (s *fakeStore) IncrementRunCounters(ctx context.Context, orgID, id string, delta domain.RunCounterDelta) (*domain.ExplorationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[id]
	if !ok || run.OrgID != orgID {
		return nil, domain.NotFoundError("exploration run")
	}
	run.Counters = run.Counters.Add(delta)
	run.PagesFetched += delta.PagesFetched
	run.ArticlesFound += delta.ArticlesFound
	run.ArticlesDelivered += delta.ArticlesDelivered
	run.LLMCallsUsed += delta.LLMCallsUsed
	run.TokensUsed += delta.TokensUsed
	run.FailedNodes += delta.FailedNodes
	return run, nil
}

func (s *fakeStore) ConsumeBudget(ctx context.Context, orgID, id string, cost domain.BudgetCost) (*domain.ExplorationRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[id]
	if !ok || run.OrgID != orgID {
		return nil, domain.NotFoundError("exploration run")
	}
	usage := run.BudgetUsage
	usage.PagesFetched += cost.Pages
	usage.LLMCallsUsed += cost.LLMCalls
	usage.TokensUsed += cost.Tokens
	usage.ElapsedSeconds += cost.ElapsedSeconds
	if usage.PagesFetched > run.Guardrails.MaxPages {
		return nil, domain.BudgetExhausted("page budget exhausted")
	}
	if usage.LLMCallsUsed > run.Guardrails.MaxLLMCalls {
		return nil, domain.BudgetExhausted("llm call budget exhausted")
	}
	if usage.TokensUsed > run.Guardrails.MaxTokens {
		return nil, domain.BudgetExhausted("token budget exhausted")
	}
	if usage.ElapsedSeconds > run.Guardrails.TimeBudgetSeconds {
		return nil, domain.BudgetExhausted("time budget exhausted")
	}
	run.BudgetUsage = usage
	return run, nil
}

func (s *fakeStore) GetBlueprint(ctx context.Context, orgID, id string) (*domain.ExplorationBlueprint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blueprint, ok := s.blueprints[id]
	if !ok || blueprint.OrgID != orgID {
		return nil, domain.NotFoundError("exploration blueprint")
	}
	return blueprint, nil
}

func (s *fakeStore) MatchBlueprintForHost(ctx context.Context, orgID, host string) (*domain.ExplorationBlueprint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, blueprint := range s.blueprints {
		if blueprint.OrgID == orgID && blueprint.MatchHost == host {
			return blueprint, nil
		}
	}
	return nil, domain.NotFoundError("exploration blueprint")
}

func (s *fakeStore) CreateBlueprintVersion(ctx context.Context, version *domain.ExplorationBlueprintVersion) (*domain.ExplorationBlueprintVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if version.ID == "" {
		version.ID = s.nextID("bpv")
	}
	version.Version = len(s.blueprintVersions) + 1
	s.blueprintVersions = append(s.blueprintVersions, version)
	return version, nil
}

func (s *fakeStore) ApproveBlueprintVersion(ctx context.Context, orgID, blueprintID string, version int, approvedByID string) (*domain.ExplorationBlueprint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blueprint, ok := s.blueprints[blueprintID]
	if !ok || blueprint.OrgID != orgID {
		return nil, domain.NotFoundError("exploration blueprint")
	}
	blueprint.Status = domain.BlueprintStatusActive
	return blueprint, nil
}

func (s *fakeStore) RecordBlueprintOutcome(ctx context.Context, orgID, blueprintID string, outcome domain.BlueprintOutcome) (*domain.ExplorationBlueprint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blueprint, ok := s.blueprints[blueprintID]
	if !ok || blueprint.OrgID != orgID {
		return nil, domain.NotFoundError("exploration blueprint")
	}
	if outcome.Success {
		blueprint.ReliabilityScore += 0.05
	} else {
		blueprint.ReliabilityScore -= 0.1
		blueprint.ConsecutiveFailures++
		if blueprint.ConsecutiveFailures >= 2 {
			blueprint.Status = domain.BlueprintStatusDegraded
		}
	}
	return blueprint, nil
}

func (s *fakeStore) UpsertNodes(ctx context.Context, orgID string, nodes []*domain.ExplorationNode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, node := range nodes {
		node.OrgID = orgID
		if node.ID == "" {
			node.ID = s.nextID("node")
		}
		if node.Status == "" {
			node.Status = domain.NodeStatusQueued
		}
		found := ""
		for id, existing := range s.nodes {
			if existing.RunID == node.RunID && existing.URLFingerprint == node.URLFingerprint {
				found = id
				break
			}
		}
		if found != "" {
			existing := s.nodes[found]
			node.ID = found
			if existing.Status == domain.NodeStatusQueued {
				existing.Kind = node.Kind
				existing.Title = node.Title
				existing.PriorityScore = node.PriorityScore
				existing.FreshnessScore = node.FreshnessScore
			}
			continue
		}
		s.nodes[node.ID] = node
		s.nodeOrder = append(s.nodeOrder, node.ID)
	}
	return nil
}

func (s *fakeStore) ClaimQueuedNodes(ctx context.Context, orgID, runID string, limit int) ([]*domain.ExplorationNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		return []*domain.ExplorationNode{}, nil
	}
	queued := make([]*domain.ExplorationNode, 0)
	for _, id := range s.nodeOrder {
		node := s.nodes[id]
		if node.RunID == runID && node.OrgID == orgID && node.Status == domain.NodeStatusQueued {
			queued = append(queued, node)
		}
	}
	sortNodesByPriority(queued)
	if len(queued) > limit {
		queued = queued[:limit]
	}
	for _, node := range queued {
		node.Status = domain.NodeStatusFetching
	}
	return queued, nil
}

func (s *fakeStore) GetNode(ctx context.Context, orgID, id string) (*domain.ExplorationNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	node, ok := s.nodes[id]
	if !ok || node.OrgID != orgID {
		return nil, domain.NotFoundError("exploration node")
	}
	return node, nil
}

func (s *fakeStore) UpdateNodeOutcome(ctx context.Context, node *domain.ExplorationNode) (*domain.ExplorationNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.nodes[node.ID]; !ok {
		return nil, domain.NotFoundError("exploration node")
	}
	s.nodes[node.ID] = node
	return node, nil
}

func (s *fakeStore) ListNodes(ctx context.Context, filter domain.NodeFilter) ([]*domain.ExplorationNode, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.ExplorationNode, 0)
	for _, id := range s.nodeOrder {
		node := s.nodes[id]
		if node.RunID != filter.RunID || node.OrgID != filter.OrgID {
			continue
		}
		if filter.Status != nil && node.Status != *filter.Status {
			continue
		}
		out = append(out, node)
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out, len(out), nil
}

func (s *fakeStore) RequeueFailedNodes(ctx context.Context, orgID, runID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, id := range s.nodeOrder {
		node := s.nodes[id]
		if node.RunID == runID && node.OrgID == orgID && node.Status == domain.NodeStatusFailed {
			node.Status = domain.NodeStatusQueued
			node.LastError = nil
			count++
		}
	}
	return count, nil
}

func (s *fakeStore) AppendStep(ctx context.Context, step *domain.ExplorationStep) (*domain.ExplorationStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if step.ID == "" {
		step.ID = s.nextID("step")
	}
	sequence := 0
	for _, existing := range s.steps {
		if existing.RunID == step.RunID {
			sequence++
		}
	}
	step.Sequence = sequence + 1
	step.CreatedAt = time.Now().UTC()
	s.steps = append(s.steps, step)
	return step, nil
}

func (s *fakeStore) ListSteps(ctx context.Context, filter domain.StepFilter) ([]*domain.ExplorationStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.ExplorationStep, 0)
	for _, step := range s.steps {
		if step.RunID == filter.RunID && step.OrgID == filter.OrgID {
			out = append(out, step)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// fakes for the domain ports

type fakeFetcher struct {
	mu       sync.Mutex
	pages    map[string]domain.PageFetchResult
	seeds    domain.SeedFetchResult
	pageErrs map[string]error
	calls    int
}

func (f *fakeFetcher) DiscoverSeeds(ctx context.Context, req domain.SeedFetchRequest) (domain.SeedFetchResult, error) {
	return f.seeds, nil
}

func (f *fakeFetcher) FetchPage(ctx context.Context, req domain.PageFetchRequest) (domain.PageFetchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if err, ok := f.pageErrs[req.URL]; ok {
		return domain.PageFetchResult{URL: req.URL, FetchedAt: time.Now()}, err
	}
	page, ok := f.pages[req.URL]
	if !ok {
		return domain.PageFetchResult{URL: req.URL, HTTPStatus: 200, Markdown: "no fixture", FetchedAt: time.Now()}, nil
	}
	return page, nil
}

type fakePlanner struct {
	decision *domain.PlanDecision
	err      error
	calls    int
}

func (p *fakePlanner) PlanStep(ctx context.Context, req domain.PlanStepRequest) (*domain.PlanDecision, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	return p.decision, nil
}

type fakeMemory struct {
	verdict  domain.DriftVerdict
	proposal *domain.BlueprintPatchProposal
}

func (m *fakeMemory) EvaluateDrift(blueprint domain.ExplorationBlueprint, evidence domain.RunEvidence) domain.DriftVerdict {
	return m.verdict
}

func (m *fakeMemory) ProposeBlueprintPatch(ctx context.Context, req domain.ReflectRequest) (*domain.BlueprintPatchProposal, error) {
	return m.proposal, nil
}

type fakeDelivery struct {
	mu       sync.Mutex
	requests []domain.DeliverArticleRequest
	deliver  bool
}

func (d *fakeDelivery) DeliverArticle(ctx context.Context, req domain.DeliverArticleRequest) (domain.DeliverArticleResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requests = append(d.requests, req)
	if req.DryRun {
		return domain.DeliverArticleResult{NodeID: req.NodeID, Delivered: false, QualityScore: 0.8}, nil
	}
	itemID := "item-" + req.NodeID
	return domain.DeliverArticleResult{NodeID: req.NodeID, Delivered: d.deliver, ItemID: &itemID, QualityScore: 0.8}, nil
}

func (d *fakeDelivery) DeliverNodeByID(ctx context.Context, orgID, actorID, nodeID string) (domain.DeliverArticleResult, error) {
	return domain.DeliverArticleResult{NodeID: nodeID}, nil
}

type fakeQueue struct {
	mu      sync.Mutex
	ticks   []domain.EnqueueRunTickRequest
	reflect []domain.EnqueueReflectRequest
}

func (q *fakeQueue) EnqueueRunTick(ctx context.Context, req domain.EnqueueRunTickRequest) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ticks = append(q.ticks, req)
	return nil
}

func (q *fakeQueue) EnqueueReflect(ctx context.Context, req domain.EnqueueReflectRequest) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.reflect = append(q.reflect, req)
	return nil
}

func (q *fakeQueue) tickCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.ticks)
}

type fakeEvents struct {
	mu     sync.Mutex
	events []domain.RunRealtimeEvent
}

func (e *fakeEvents) PublishRunEvent(ctx context.Context, event domain.RunEvent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, event)
	return nil
}

// ---------------------------------------------------------------------------
// helpers

func articlePage(url string) domain.PageFetchResult {
	body := strings.Repeat("This is a long breaking news article body sentence. ", 60)
	return domain.PageFetchResult{
		URL:         url,
		FinalURL:    url,
		HTTPStatus:  200,
		Title:       "Breaking test article",
		Markdown:    "# Breaking\n\n" + body,
		ContentText: body,
		FetchedAt:   time.Now(),
	}
}

func listPage(url string) domain.PageFetchResult {
	links := make([]domain.FetchedLink, 0, 6)
	for index := 0; index < 6; index++ {
		links = append(links, domain.FetchedLink{Href: "https://example.com/world/2026/11/2" + string(rune('0'+index)) + "/story-slug-" + string(rune('a'+index)), Text: "story"})
	}
	return domain.PageFetchResult{
		URL:        url,
		FinalURL:   url,
		HTTPStatus: 200,
		Title:      "World",
		Markdown:   "short index text",
		Links:      links,
		FetchedAt:  time.Now(),
	}
}

func drive(t *testing.T, runner *Runner, orgID, runID string) *domain.ExplorationRun {
	t.Helper()
	for iteration := 0; iteration < 300; iteration++ {
		if _, err := runner.ExecuteStep(context.Background(), orgID, runID); err != nil {
			t.Fatalf("ExecuteStep: %v", err)
		}
		run, err := runner.store.GetRun(context.Background(), orgID, runID)
		if err != nil {
			t.Fatalf("GetRun: %v", err)
		}
		if run.Status == domain.RunStatusReflecting {
			if err := runner.ExecuteReflect(context.Background(), orgID, runID); err != nil {
				t.Fatalf("ExecuteReflect: %v", err)
			}
			run, err = runner.store.GetRun(context.Background(), orgID, runID)
			if err != nil {
				t.Fatalf("GetRun: %v", err)
			}
		}
		if run.Status.IsTerminal() {
			return run
		}
	}
	run, _ := runner.store.GetRun(context.Background(), orgID, runID)
	return run
}

// ---------------------------------------------------------------------------
// tests

func TestDryRunAndProductionShareStateMachine(t *testing.T) {
	ctx := context.Background()

	// dry_run: same engine, but delivery is scored only, never ingested.
	dryStore := newFakeStore()
	dryDelivery := &fakeDelivery{deliver: true}
	dryFetcher := &fakeFetcher{pages: map[string]domain.PageFetchResult{
		"https://example.com/a": articlePage("https://example.com/a"),
	}}
	dryRunner := NewRunner(RunnerOptions{Store: dryStore, Fetcher: dryFetcher, DeliveryBridge: dryDelivery})
	dryRun, err := dryRunner.StartRun(ctx, domain.StartRunRequest{
		OrgID:    "org-1",
		Mode:     domain.RunModeDryRun,
		SeedURLs: []string{"https://example.com/a"},
	})
	if err != nil {
		t.Fatalf("dry StartRun: %v", err)
	}
	if dryRun.Status != domain.RunStatusCompleted {
		t.Fatalf("dry run status = %s, want completed", dryRun.Status)
	}
	if len(dryDelivery.requests) != 1 || !dryDelivery.requests[0].DryRun {
		t.Fatalf("dry run delivery requests = %+v, want one dry_run call", dryDelivery.requests)
	}
	if dryRun.Counters.ArticlesDelivered != 0 {
		t.Fatalf("dry run delivered = %d, want 0", dryRun.Counters.ArticlesDelivered)
	}

	// production: identical state machine, real ingestion path.
	prodStore := newFakeStore()
	prodDelivery := &fakeDelivery{deliver: true}
	prodFetcher := &fakeFetcher{pages: map[string]domain.PageFetchResult{
		"https://example.com/a": articlePage("https://example.com/a"),
	}}
	prodQueue := &fakeQueue{}
	prodRunner := NewRunner(RunnerOptions{Store: prodStore, Fetcher: prodFetcher, DeliveryBridge: prodDelivery, QueueProducer: prodQueue})
	prodRun, err := prodRunner.StartRun(ctx, domain.StartRunRequest{
		OrgID:    "org-1",
		Mode:     domain.RunModeProduction,
		SeedURLs: []string{"https://example.com/a"},
	})
	if err != nil {
		t.Fatalf("prod StartRun: %v", err)
	}
	if prodRun.Status != domain.RunStatusPlanning {
		t.Fatalf("prod run status after StartRun = %s, want planning", prodRun.Status)
	}
	if prodQueue.tickCount() != 1 {
		t.Fatalf("prod StartRun enqueued ticks = %d, want 1", prodQueue.tickCount())
	}
	final := drive(t, prodRunner, "org-1", prodRun.ID)
	if final.Status != domain.RunStatusCompleted {
		t.Fatalf("prod run final status = %s, want completed", final.Status)
	}
	if len(prodDelivery.requests) != 1 || prodDelivery.requests[0].DryRun {
		t.Fatalf("prod delivery request = %+v, want non-dry", prodDelivery.requests)
	}
}

func TestAutoIngestDeliversArticles(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	delivery := &fakeDelivery{deliver: true}
	fetcher := &fakeFetcher{pages: map[string]domain.PageFetchResult{
		"https://example.com/a": articlePage("https://example.com/a"),
	}}
	runner := NewRunner(RunnerOptions{Store: store, Fetcher: fetcher, DeliveryBridge: delivery, QueueProducer: &fakeQueue{}})

	policy := domain.DefaultDeliveryPolicy()
	if !policy.AutoIngestToItems {
		t.Fatalf("DefaultDeliveryPolicy.AutoIngestToItems = false, want true")
	}
	run, err := runner.StartRun(ctx, domain.StartRunRequest{
		OrgID:          "org-1",
		Mode:           domain.RunModeProduction,
		SeedURLs:       []string{"https://example.com/a"},
		DeliveryPolicy: policy,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	final := drive(t, runner, "org-1", run.ID)
	if final.Counters.ArticlesFound != 1 {
		t.Fatalf("articlesFound = %d, want 1", final.Counters.ArticlesFound)
	}
	if final.Counters.ArticlesDelivered != 1 {
		t.Fatalf("articlesDelivered = %d, want 1", final.Counters.ArticlesDelivered)
	}
	if len(delivery.requests) != 1 || delivery.requests[0].DryRun {
		t.Fatalf("delivery requests = %+v, want one non-dry call", delivery.requests)
	}
}

func TestBudgetExhaustedEndsInBudgetExhausted(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	fetcher := &fakeFetcher{
		pages: map[string]domain.PageFetchResult{
			"https://example.com/a": articlePage("https://example.com/a"),
			"https://example.com/b": articlePage("https://example.com/b"),
		},
	}
	delivery := &fakeDelivery{deliver: true}
	runner := NewRunner(RunnerOptions{Store: store, Fetcher: fetcher, DeliveryBridge: delivery})

	guardrails := domain.DefaultBudgetGuardrails()
	guardrails.MaxPages = 1
	guardrails.MaxConcurrency = 1
	run, err := runner.StartRun(ctx, domain.StartRunRequest{
		OrgID:      "org-1",
		Mode:       domain.RunModeDryRun,
		SeedURLs:   []string{"https://example.com/a", "https://example.com/b"},
		Guardrails: guardrails,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Status != domain.RunStatusBudgetExhausted {
		t.Fatalf("final status = %s, want budget_exhausted (stopReason=%v)", run.Status, run.StopReason)
	}
}

func TestConsecutiveZeroYieldSaturation(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	fetcher := &fakeFetcher{
		pages: map[string]domain.PageFetchResult{
			"https://example.com/a": listPage("https://example.com/a"),
			"https://example.com/b": listPage("https://example.com/b"),
		},
	}
	planner := &fakePlanner{decision: &domain.PlanDecision{StrategyAction: domain.StrategyActionContinue, DecisionSource: domain.DecisionSourceAIPlanner}}
	runner := NewRunner(RunnerOptions{Store: store, Fetcher: fetcher, Planner: planner, DeliveryBridge: &fakeDelivery{deliver: true}})

	guardrails := domain.DefaultBudgetGuardrails()
	guardrails.MaxPages = 10
	guardrails.MaxConcurrency = 1
	guardrails.MaxZeroYieldBatches = 1
	run, err := runner.StartRun(ctx, domain.StartRunRequest{
		OrgID:      "org-1",
		Mode:       domain.RunModeDryRun,
		SeedURLs:   []string{"https://example.com/a", "https://example.com/b"},
		Guardrails: guardrails,
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Status != domain.RunStatusCompleted {
		t.Fatalf("final status = %s, want completed", run.Status)
	}
	if run.StopReason == nil || *run.StopReason != "saturated_zero_yield" {
		t.Fatalf("stopReason = %v, want saturated_zero_yield", run.StopReason)
	}
}

func TestPausedRunStopsWithoutEnqueue(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	queued := &fakeQueue{}
	runner := NewRunner(RunnerOptions{Store: store, Fetcher: &fakeFetcher{pages: map[string]domain.PageFetchResult{}}, QueueProducer: queued})

	now := time.Now().UTC()
	paused := &domain.ExplorationRun{ID: "run-paused", OrgID: "org-1", Status: domain.RunStatusPaused, Mode: domain.RunModeProduction, Guardrails: domain.DefaultBudgetGuardrails(), CreatedAt: now, UpdatedAt: now}
	store.runs[paused.ID] = paused

	result, err := runner.ExecuteStep(ctx, "org-1", paused.ID)
	if err != nil {
		t.Fatalf("ExecuteStep: %v", err)
	}
	if result.Executed {
		t.Fatalf("paused run executed, want no-op")
	}
	if result.EnqueuedTick || result.EnqueuedReflect || queued.tickCount() != 0 {
		t.Fatalf("paused run enqueued work, want none")
	}
}

func TestDegradedBlueprintFallsBackToAutoSeeds(t *testing.T) {
	ctx := context.Background()
	discovery := &fakeDiscovery{candidates: []crawlmetadata.DiscoveryCandidate{{URL: "https://example.com/2026/11/29/fresh-story"}}}
	fetcher := NewUnifiedFetcher(UnifiedFetcherOptions{Discovery: discovery, Now: time.Now})

	config := domain.DefaultBlueprintConfig("example.com")
	config.EntryStrategy.SeedMode = domain.SeedModeManual // manual alone would not call discovery
	config.EntryStrategy.UseSitemap = true
	blueprint := &domain.ExplorationBlueprint{
		ID:        "bp-1",
		OrgID:     "org-1",
		MatchHost: "example.com",
		Status:    domain.BlueprintStatusDegraded,
		Config:    config,
	}

	result, err := fetcher.DiscoverSeeds(ctx, domain.SeedFetchRequest{
		OrgID:      "org-1",
		RunID:      "run-1",
		SeedURLs:   []string{"https://example.com/"},
		Blueprint:  blueprint,
		Guardrails: domain.DefaultBudgetGuardrails(),
	})
	if err != nil {
		t.Fatalf("DiscoverSeeds: %v", err)
	}
	if !discovery.sitemapCalled {
		t.Fatalf("degraded blueprint did not fall back to auto sitemap discovery")
	}
	found := false
	for _, seed := range result.Seeds {
		if strings.Contains(seed.URL, "fresh-story") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected sitemap seed in result, got %+v", result.Seeds)
	}
}

func TestGuardrailEvaluator(t *testing.T) {
	evaluator := NewGuardrailEvaluator()
	now := time.Now()
	started := now.Add(-400 * time.Second)
	run := &domain.ExplorationRun{
		Guardrails: domain.DefaultBudgetGuardrails(),
		BudgetUsage: domain.BudgetUsage{
			PagesFetched: 5,
		},
		StartedAt: &started,
	}
	if stop, reason := evaluator.CheckBeforeStep(run, now); !stop || reason != "time_budget" {
		t.Fatalf("expected time_budget stop, got stop=%t reason=%q", stop, reason)
	}
	stop, reason, delay := evaluator.CheckAfterBatch(BatchStats{Fetched: 4, Challenges: 4}, domain.DefaultBudgetGuardrails())
	if !stop || reason != "challenge_rate_high" {
		t.Fatalf("expected challenge_rate_high, got stop=%t reason=%q delay=%v", stop, reason, delay)
	}
	stop, reason, delay = evaluator.CheckAfterBatch(BatchStats{Fetched: 5, Challenges: 1, ConsecutiveChallenges: 1}, domain.DefaultBudgetGuardrails())
	if stop || reason != "backoff_challenge" || delay <= 0 {
		t.Fatalf("expected backoff_challenge delay, got stop=%t reason=%q delay=%v", stop, reason, delay)
	}
}

// fakeDiscovery implements SitemapDiscoverer for the degraded-blueprint test.
type fakeDiscovery struct {
	sitemapCalled bool
	candidates    []crawlmetadata.DiscoveryCandidate
}

func (d *fakeDiscovery) DiscoverSitemapCandidatesForSeed(ctx context.Context, options crawlmetadata.SitemapDiscoveryOptions) (crawlmetadata.SitemapDiscoveryResult, error) {
	d.sitemapCalled = true
	return crawlmetadata.SitemapDiscoveryResult{Candidates: d.candidates}, nil
}

func (d *fakeDiscovery) DiscoverRSSCandidates(ctx context.Context, input crawlmetadata.RSSDiscoveryInput) ([]crawlmetadata.DiscoveryCandidate, error) {
	return nil, nil
}
