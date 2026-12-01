package engine

// runner.go is the unified Observe -> Plan -> Act -> Reflect state machine that
// replaces the legacy split between the dry-run trial engine and the production
// frontier engine. production, dry_run and replay all execute this
// same code; dry_run only narrows the budget and skips real ingestion.
//
// Ownership: this file owns the run lifecycle (planning -> exploring ->
// reflecting -> terminal, with paused/canceled branches), seed materialization,
// node claiming and concurrent fetch, article delivery hand-off, cluster-level
// planning, atomic budget/counter bookkeeping, blueprint reflection and the SSE
// event fan-out. It depends only on the domain contracts; every dependency
// (store, fetcher, planner, memory learner, delivery bridge, queue, publisher) is
// injected so the state machine is fully testable with fakes.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
	"github.com/wei500L/newwei/apps/api-go/internal/exploration/extract"
)

// RunnerStore is the persistence subset the state machine needs. It is a subset
// of domain.Store, so *store.MySQLStore satisfies it while tests only implement
// the methods the runner actually calls.
type RunnerStore interface {
	CreateRun(ctx context.Context, run *domain.ExplorationRun) (*domain.ExplorationRun, error)
	GetRun(ctx context.Context, orgID, id string) (*domain.ExplorationRun, error)
	TransitionRunStatus(ctx context.Context, orgID, id string, from, to domain.RunStatus, stopReason *string) (*domain.ExplorationRun, error)
	IncrementRunCounters(ctx context.Context, orgID, id string, delta domain.RunCounterDelta) (*domain.ExplorationRun, error)
	ConsumeBudget(ctx context.Context, orgID, id string, cost domain.BudgetCost) (*domain.ExplorationRun, error)

	GetBlueprint(ctx context.Context, orgID, id string) (*domain.ExplorationBlueprint, error)
	MatchBlueprintForHost(ctx context.Context, orgID, host string) (*domain.ExplorationBlueprint, error)
	CreateBlueprintVersion(ctx context.Context, version *domain.ExplorationBlueprintVersion) (*domain.ExplorationBlueprintVersion, error)
	ApproveBlueprintVersion(ctx context.Context, orgID, blueprintID string, version int, approvedByID string) (*domain.ExplorationBlueprint, error)
	RecordBlueprintOutcome(ctx context.Context, orgID, blueprintID string, outcome domain.BlueprintOutcome) (*domain.ExplorationBlueprint, error)

	UpsertNodes(ctx context.Context, orgID string, nodes []*domain.ExplorationNode) error
	ClaimQueuedNodes(ctx context.Context, orgID, runID string, limit int) ([]*domain.ExplorationNode, error)
	GetNode(ctx context.Context, orgID, id string) (*domain.ExplorationNode, error)
	UpdateNodeOutcome(ctx context.Context, node *domain.ExplorationNode) (*domain.ExplorationNode, error)
	ListNodes(ctx context.Context, filter domain.NodeFilter) ([]*domain.ExplorationNode, int, error)
	RequeueFailedNodes(ctx context.Context, orgID, runID string) (int, error)

	AppendStep(ctx context.Context, step *domain.ExplorationStep) (*domain.ExplorationStep, error)
	ListSteps(ctx context.Context, filter domain.StepFilter) ([]*domain.ExplorationStep, error)
}

// RunnerOptions wires the Runner dependencies.
type RunnerOptions struct {
	Store          RunnerStore
	Fetcher        domain.Fetcher
	Planner        domain.Planner
	MemoryLearner  domain.MemoryLearner
	DeliveryBridge domain.DeliveryBridge
	QueueProducer  domain.QueueProducer
	EventPublisher domain.EventPublisher
	Guardrails     *GuardrailEvaluator
	Now            func() time.Time
}

// Runner is the single exploration state machine.
type Runner struct {
	store    RunnerStore
	fetcher  domain.Fetcher
	planner  domain.Planner
	memory   domain.MemoryLearner
	delivery domain.DeliveryBridge
	queue    domain.QueueProducer
	events   domain.EventPublisher

	guardrails *GuardrailEvaluator
	now        func() time.Time

	mu        sync.Mutex
	zeroYield map[string]int
}

// NewRunner builds a Runner, filling in the default guardrail evaluator and clock.
func NewRunner(opts RunnerOptions) *Runner {
	runner := &Runner{
		store:      opts.Store,
		fetcher:    opts.Fetcher,
		planner:    opts.Planner,
		memory:     opts.MemoryLearner,
		delivery:   opts.DeliveryBridge,
		queue:      opts.QueueProducer,
		events:     opts.EventPublisher,
		guardrails: opts.Guardrails,
		now:        opts.Now,
		zeroYield:  map[string]int{},
	}
	if runner.guardrails == nil {
		runner.guardrails = NewGuardrailEvaluator()
	}
	if runner.now == nil {
		runner.now = time.Now
	}
	return runner
}

// StartRun validates the request, creates the run and initial seed nodes and
// either drives a synchronous dry run to completion or enqueues the async tick.
func (r *Runner) StartRun(ctx context.Context, req domain.StartRunRequest) (*domain.ExplorationRun, error) {
	if strings.TrimSpace(req.OrgID) == "" {
		return nil, domain.InvalidInput("orgId is required")
	}
	if len(req.SeedURLs) == 0 {
		return nil, domain.InvalidInput("seedUrls must not be empty")
	}
	seeds := make([]string, 0, len(req.SeedURLs))
	for _, seed := range req.SeedURLs {
		trimmed := strings.TrimSpace(seed)
		if !isHTTPURL(trimmed) {
			return nil, domain.InvalidInput("seedUrls must be valid http(s) URLs: " + trimmed)
		}
		seeds = append(seeds, trimmed)
	}

	mode := req.Mode
	if mode == "" {
		mode = domain.RunModeProduction
	}
	if !mode.Valid() {
		return nil, domain.InvalidInput("invalid run mode")
	}

	guardrails := req.Guardrails
	if guardrails == (domain.BudgetGuardrails{}) {
		guardrails = domain.DefaultBudgetGuardrails()
	}
	guardrails.Normalize()
	if mode == domain.RunModeDryRun {
		guardrails = narrowDryRunGuardrails(guardrails)
	}

	policy := req.DeliveryPolicy
	if policy == (domain.DeliveryPolicy{}) {
		policy = domain.DefaultDeliveryPolicy()
	}
	policy.Normalize()

	blueprint, err := r.resolveBlueprint(ctx, req)
	if err != nil {
		return nil, err
	}

	run := &domain.ExplorationRun{
		OrgID:          req.OrgID,
		MissionID:      req.MissionID,
		Mode:           mode,
		Status:         domain.RunStatusPlanning,
		GoalPrompt:     req.GoalPrompt,
		SeedURLs:       seeds,
		TopicKeywords:  req.TopicKeywords,
		Guardrails:     guardrails,
		DeliveryPolicy: policy,
		CreatedByID:    req.CreatedByID,
	}
	if blueprint != nil {
		blueprintID := blueprint.ID
		run.BlueprintID = &blueprintID
		if blueprint.ActiveVersion != nil {
			run.BlueprintVersion = blueprint.ActiveVersion
		}
	}
	if req.NewsSourceID != nil {
		run.DeliveryPolicy.NewsSourceID = req.NewsSourceID
	}

	created, err := r.store.CreateRun(ctx, run)
	if err != nil {
		return nil, err
	}
	if err := r.seedInitialNodes(ctx, created, blueprint); err != nil {
		return nil, err
	}

	if mode == domain.RunModeDryRun {
		return r.driveToCompletion(ctx, req.OrgID, created.ID)
	}
	if r.queue != nil {
		if err := r.queue.EnqueueRunTick(ctx, domain.EnqueueRunTickRequest{OrgID: req.OrgID, RunID: created.ID}); err != nil {
			return created, err
		}
	}
	return created, nil
}

// resolveBlueprint loads the explicit blueprint or matches one for the first seed
// host. A missing blueprint is not an error: the run explores from auto seeds.
func (r *Runner) resolveBlueprint(ctx context.Context, req domain.StartRunRequest) (*domain.ExplorationBlueprint, error) {
	if req.BlueprintID != nil && strings.TrimSpace(*req.BlueprintID) != "" {
		return r.store.GetBlueprint(ctx, req.OrgID, *req.BlueprintID)
	}
	host, _ := seedHostOrigin(req.SeedURLs, nil)
	if host == "" {
		return nil, nil
	}
	blueprint, err := r.store.MatchBlueprintForHost(ctx, req.OrgID, host)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return blueprint, nil
}

// seedInitialNodes materializes the operator seed URLs as depth-0 seed nodes so
// the frontier has work even before Observe discovers extra seeds.
func (r *Runner) seedInitialNodes(ctx context.Context, run *domain.ExplorationRun, blueprint *domain.ExplorationBlueprint) error {
	now := r.now()
	nodes := make([]*domain.ExplorationNode, 0, len(run.SeedURLs))
	for _, seed := range run.SeedURLs {
		canon, ok := extract.CanonicalizeURL(seed, "", nil)
		if !ok {
			continue
		}
		nodes = append(nodes, &domain.ExplorationNode{
			RunID:          run.ID,
			OrgID:          run.OrgID,
			URL:            seed,
			CanonicalURL:   stringPtr(canon.Canonical),
			URLFingerprint: canon.Fingerprint,
			Kind:           domain.NodeKindSeed,
			Status:         domain.NodeStatusQueued,
			Depth:          0,
			PriorityScore:  1,
			DiscoveredAt:   now,
		})
	}
	if len(nodes) == 0 {
		return nil
	}
	if err := r.store.UpsertNodes(ctx, run.OrgID, nodes); err != nil {
		return err
	}
	_, err := r.store.IncrementRunCounters(ctx, run.OrgID, run.ID, domain.RunCounterDelta{
		TotalNodes:  len(nodes),
		QueuedNodes: len(nodes),
	})
	return err
}

// driveToCompletion runs the dry-run loop: ExecuteStep until the run is terminal,
// calling ExecuteReflect as soon as it reaches reflecting.
func (r *Runner) driveToCompletion(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error) {
	const maxIterations = 1000
	for iteration := 0; iteration < maxIterations; iteration++ {
		if _, err := r.ExecuteStep(ctx, orgID, runID); err != nil {
			return nil, err
		}
		run, err := r.store.GetRun(ctx, orgID, runID)
		if err != nil {
			return nil, err
		}
		if run.Status == domain.RunStatusReflecting {
			if err := r.ExecuteReflect(ctx, orgID, runID); err != nil {
				return nil, err
			}
			run, err = r.store.GetRun(ctx, orgID, runID)
			if err != nil {
				return nil, err
			}
		}
		if run.Status.IsTerminal() {
			return run, nil
		}
	}
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// ExecuteStep advances the run by at most one batch. It is idempotent: terminal
// or paused runs return immediately without enqueuing follow-up work.
func (r *Runner) ExecuteStep(ctx context.Context, orgID, runID string) (domain.StepTickResult, error) {
	result := domain.StepTickResult{RunID: runID}
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return result, err
	}
	result.Status = run.Status
	result.StopReason = run.StopReason
	if run.Status.IsTerminal() || run.Status == domain.RunStatusPaused {
		return result, nil
	}

	if run.Status == domain.RunStatusPlanning {
		if err := r.discoverSeeds(ctx, run); err != nil {
			return result, err
		}
		run, err = r.store.GetRun(ctx, orgID, runID)
		if err != nil {
			return result, err
		}
		result.Status = run.Status
	}
	if run.Status != domain.RunStatusExploring {
		return result, nil
	}

	run.BudgetUsage.ZeroYieldBatches = r.zeroYieldCount(runID)
	now := r.now()
	if stop, reason := r.guardrails.CheckBeforeStep(run, now); stop {
		return r.beginReflect(ctx, run, reason, result)
	}

	limit := run.Guardrails.MaxConcurrency
	if limit <= 0 {
		limit = 1
	}
	remaining := run.Guardrails.MaxPages - run.BudgetUsage.PagesFetched
	if remaining < limit {
		limit = remaining
	}
	if limit <= 0 {
		return r.beginReflect(ctx, run, "max_pages", result)
	}

	nodes, err := r.store.ClaimQueuedNodes(ctx, orgID, runID, limit)
	if err != nil {
		return result, err
	}
	if len(nodes) == 0 {
		return r.beginReflect(ctx, run, "", result)
	}

	batch := r.processBatch(ctx, run, nodes, now)

	delta := domain.RunCounterDelta{
		TotalNodes:        batch.newNodes,
		QueuedNodes:       batch.newNodes,
		CompletedNodes:    batch.completed,
		FailedNodes:       batch.failed,
		SkippedNodes:      batch.skipped,
		ArticlesFound:     batch.articlesFound,
		ArticlesDelivered: batch.delivered,
		ArticlesRejected:  batch.rejected,
		PagesFetched:      batch.fetched,
		LLMCallsUsed:      batch.llmCalls,
		TokensUsed:        batch.tokens,
	}
	if _, err := r.store.IncrementRunCounters(ctx, orgID, runID, delta); err != nil {
		return result, err
	}
	if batch.fetched > 0 {
		elapsed := elapsedDelta(run, now)
		if _, err := r.store.ConsumeBudget(ctx, orgID, runID, domain.BudgetCost{Pages: batch.fetched, ElapsedSeconds: elapsed}); err != nil {
			if domain.IsBudgetExhausted(err) {
				return r.beginReflect(ctx, run, "max_pages", result)
			}
			return result, err
		}
	}
	r.recordZeroYield(runID, batch.articlesFound)
	r.publishState(ctx, orgID, runID)

	result.Executed = true
	result.NodesProcessed = len(nodes)
	result.ArticlesDelivered = batch.delivered

	stop, stopReason, delay := r.guardrails.CheckAfterBatch(BatchStats{
		Fetched:               batch.fetched,
		Challenges:            batch.challenges,
		Articles:              batch.articlesFound,
		Failed:                batch.failed,
		ConsecutiveChallenges: batch.consecutiveChallenges,
	}, run.Guardrails)
	if stop {
		return r.beginReflect(ctx, run, stopReason, result)
	}
	if batch.stopSaturated {
		return r.beginReflect(ctx, run, string(domain.StrategyActionStopSaturated), result)
	}
	if batch.stopBudget {
		return r.beginReflect(ctx, run, "max_llm_calls", result)
	}

	latest, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return result, err
	}
	result.Status = latest.Status
	if latest.Status.IsTerminal() || latest.Status == domain.RunStatusPaused {
		return result, nil
	}
	if r.hasQueued(ctx, orgID, runID) {
		if r.queue != nil {
			if err := r.queue.EnqueueRunTick(ctx, domain.EnqueueRunTickRequest{OrgID: orgID, RunID: runID, Delay: delay}); err != nil {
				return result, err
			}
			result.EnqueuedTick = true
		}
		return result, nil
	}
	return r.beginReflect(ctx, latest, "", result)
}

// batchOutcome aggregates one batch for counter and guardrail updates.
type batchOutcome struct {
	fetched               int
	completed             int
	failed                int
	skipped               int
	articlesFound         int
	delivered             int
	rejected              int
	challenges            int
	consecutiveChallenges int
	newNodes              int
	llmCalls              int
	tokens                int
	stopSaturated         bool
	stopBudget            bool
}

// nodeFetchResult is one claimed node after its fetch/digest pass.
type nodeFetchResult struct {
	node    *domain.ExplorationNode
	fetch   domain.PageFetchResult
	digest  extract.PageStructuralDigest
	err     error
	skipped bool
}

// processBatch fetches every claimed node with a bounded worker pool and then
// folds the outcomes sequentially so counters and store writes stay race-free.
func (r *Runner) processBatch(ctx context.Context, run *domain.ExplorationRun, nodes []*domain.ExplorationNode, now time.Time) batchOutcome {
	scope := scopePolicyFor(blueprintOf(run, r.store, ctx), firstHost(run.SeedURLs), run.Guardrails)
	rules := heuristicRulesFor(blueprintOf(run, r.store, ctx), run.TopicKeywords, run.Guardrails)
	timeoutSeconds := 30
	if run.Guardrails.TimeBudgetSeconds > 0 && run.Guardrails.TimeBudgetSeconds < timeoutSeconds {
		timeoutSeconds = run.Guardrails.TimeBudgetSeconds
	}

	results := make([]nodeFetchResult, len(nodes))
	concurrency := run.Guardrails.MaxConcurrency
	if concurrency <= 0 {
		concurrency = 1
	}
	semaphore := make(chan struct{}, concurrency)
	var waitGroup sync.WaitGroup
	for index, node := range nodes {
		waitGroup.Add(1)
		go func(index int, node *domain.ExplorationNode) {
			defer waitGroup.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			fetch, err := r.fetcher.FetchPage(ctx, domain.PageFetchRequest{
				OrgID:          run.OrgID,
				RunID:          run.ID,
				NodeID:         node.ID,
				URL:            node.URL,
				Depth:          node.Depth,
				RobotsPolicy:   run.Guardrails.RobotsPolicy,
				TimeoutSeconds: timeoutSeconds,
			})
			result := nodeFetchResult{node: node, fetch: fetch, err: err}
			if err != nil {
				if errors.Is(err, ErrRobotsDisallowed) {
					result.skipped = true
				}
				results[index] = result
				return
			}
			result.digest = extract.BuildPageDigest(extract.RawPageInput{
				URL:         fetch.URL,
				FinalURL:    fetch.FinalURL,
				Title:       fetch.Title,
				Markdown:    fetch.Markdown,
				HTMLSnippet: fetch.HTMLSnippet,
				StatusCode:  fetch.HTTPStatus,
				Links:       toRawLinks(fetch.Links),
				Now:         now,
			}, scope, rules)
			results[index] = result
		}(index, node)
	}
	waitGroup.Wait()

	batch := batchOutcome{}
	consecutive := 0
	for _, result := range results {
		if result.skipped {
			result.node.Status = domain.NodeStatusSkipped
			result.node.LastError = stringPtr(ErrRobotsDisallowed.Error())
			result.node.FetchedAt = timePtr(now)
			_, _ = r.store.UpdateNodeOutcome(ctx, result.node)
			batch.skipped++
			consecutive = 0
			continue
		}
		if result.err != nil {
			batch.fetched++
			batch.failed++
			result.node.Status = domain.NodeStatusFailed
			result.node.LastError = stringPtr(result.err.Error())
			result.node.FetchedAt = timePtr(now)
			_, _ = r.store.UpdateNodeOutcome(ctx, result.node)
			if isChallengeError(result.err) {
				batch.challenges++
				consecutive++
				if consecutive > batch.consecutiveChallenges {
					batch.consecutiveChallenges = consecutive
				}
			} else {
				consecutive = 0
			}
			continue
		}

		batch.fetched++
		if result.digest.Challenge.Detected {
			batch.challenges++
			batch.failed++
			consecutive++
			if consecutive > batch.consecutiveChallenges {
				batch.consecutiveChallenges = consecutive
			}
			result.node.Status = domain.NodeStatusFailed
			result.node.HTTPStatus = intPtr(result.fetch.HTTPStatus)
			result.node.LastError = stringPtr(result.digest.Challenge.Reason)
			result.node.FetchedAt = timePtr(now)
			_, _ = r.store.UpdateNodeOutcome(ctx, result.node)
			r.writeStep(ctx, run, domain.StepPhaseGuardrail, "Challenge detected", result.digest.Challenge.Reason, nil, &domain.StepMetrics{FetchedCount: 1})
			continue
		}
		consecutive = 0

		isArticle := result.digest.LikelyPageKind == string(domain.NodeKindArticle) || result.node.Kind == domain.NodeKindArticle
		if result.fetch.Title != "" {
			result.node.Title = stringPtr(result.fetch.Title)
		}
		result.node.FetchedAt = timePtr(now)

		if isArticle {
			batch.articlesFound++
			r.deliverArticle(ctx, run, result.node, result.fetch, result.digest, &batch)
		} else {
			result.node.Status = domain.NodeStatusCompleted
			result.node.QualityScore = nil
			_, _ = r.store.UpdateNodeOutcome(ctx, result.node)
			batch.completed++
		}

		if !isArticle && r.planner != nil && result.node.Depth < run.Guardrails.MaxDepth && len(result.digest.Clusters) > 0 {
			decision, planErr := r.planStep(ctx, run, result.node, result.fetch, result.digest, now)
			if planErr != nil {
				if domain.IsBudgetExhausted(planErr) {
					batch.stopBudget = true
				} else {
					r.writeStep(ctx, run, domain.StepPhasePlan, "Plan failed", planErr.Error(), nil, nil)
				}
			} else if decision != nil {
				batch.llmCalls++
				batch.tokens += decision.TokensUsed
				newNodes := nodesFromDecision(run, result.node, decision, now)
				if len(newNodes) > 0 {
					if err := r.store.UpsertNodes(ctx, run.OrgID, newNodes); err != nil {
						r.writeStep(ctx, run, domain.StepPhasePlan, "Plan persist failed", err.Error(), nil, nil)
					} else {
						batch.newNodes += len(newNodes)
					}
				}
				r.writeStep(ctx, run, domain.StepPhasePlan, "Cluster plan", decision.DecisionReason, decisionPayloadOf(decision), &domain.StepMetrics{
					CandidateCount: len(result.digest.Clusters),
					SelectedCount:  len(newNodes),
					LLMCalls:       1,
					TokensUsed:     decision.TokensUsed,
				})
				if decision.StrategyAction == domain.StrategyActionStopSaturated {
					batch.stopSaturated = true
				}
			}
		}
	}
	return batch
}

// deliverArticle hands one article to the delivery bridge (dry_run only scores),
// records the outcome and appends a deliver step.
func (r *Runner) deliverArticle(ctx context.Context, run *domain.ExplorationRun, node *domain.ExplorationNode, fetch domain.PageFetchResult, digest extract.PageStructuralDigest, batch *batchOutcome) {
	if r.delivery == nil {
		node.Status = domain.NodeStatusCompleted
		batch.completed++
		_, _ = r.store.UpdateNodeOutcome(ctx, node)
		return
	}
	article := domain.ExtractedArticle{
		URL:          fetch.URL,
		CanonicalURL: fetch.FinalURL,
		Title:        fetch.Title,
		ContentText:  fetch.ContentText,
		Markdown:     fetch.Markdown,
		Language:     digest.DetectedLanguage,
		LinkDensity:  digest.LinkDensity,
		NodeID:       node.ID,
	}
	outcome, err := r.delivery.DeliverArticle(ctx, domain.DeliverArticleRequest{
		OrgID:   run.OrgID,
		RunID:   run.ID,
		NodeID:  node.ID,
		ActorID: run.CreatedByID,
		Policy:  run.DeliveryPolicy,
		Article: article,
		DryRun:  run.Mode == domain.RunModeDryRun,
	})
	if err != nil {
		node.Status = domain.NodeStatusFailed
		node.LastError = stringPtr(err.Error())
		batch.failed++
		_, _ = r.store.UpdateNodeOutcome(ctx, node)
		return
	}
	node.QualityScore = floatPtr(outcome.QualityScore)
	if outcome.Delivered {
		node.DeliveredItemID = outcome.ItemID
		batch.delivered++
	} else if len(outcome.RejectReasons) > 0 {
		batch.rejected++
	}
	node.Status = domain.NodeStatusCompleted
	_, _ = r.store.UpdateNodeOutcome(ctx, node)
	r.writeStep(ctx, run, domain.StepPhaseDeliver, "Deliver article", deliverSummary(outcome), nil, &domain.StepMetrics{ArticlesFound: 1})
}

// planStep atomically debits one LLM call, asks the planner for a cluster plan and
// debits the tokens it reported.
func (r *Runner) planStep(ctx context.Context, run *domain.ExplorationRun, node *domain.ExplorationNode, fetch domain.PageFetchResult, digest extract.PageStructuralDigest, now time.Time) (*domain.PlanDecision, error) {
	if _, err := r.store.ConsumeBudget(ctx, run.OrgID, run.ID, domain.BudgetCost{LLMCalls: 1}); err != nil {
		return nil, err
	}
	decision, err := r.planner.PlanStep(ctx, domain.PlanStepRequest{
		OrgID:           run.OrgID,
		RunID:           run.ID,
		NodeID:          &node.ID,
		PageURL:         fetch.URL,
		Depth:           node.Depth,
		GoalPrompt:      run.GoalPrompt,
		TopicKeywords:   run.TopicKeywords,
		RemainingBudget: budgetRemaining(run),
		Digest:          digestToDomain(digest),
	})
	if err != nil {
		return nil, err
	}
	if decision != nil && decision.TokensUsed > 0 {
		if _, err := r.store.ConsumeBudget(ctx, run.OrgID, run.ID, domain.BudgetCost{Tokens: decision.TokensUsed}); err != nil {
			return nil, err
		}
	}
	return decision, nil
}

// discoverSeeds materializes the Observe phase: enumerate seeds, upsert the new
// nodes, append the observe step and CAS planning -> exploring.
func (r *Runner) discoverSeeds(ctx context.Context, run *domain.ExplorationRun) error {
	blueprint := blueprintOf(run, r.store, ctx)
	var seeds []domain.SeedCandidate
	if r.fetcher != nil {
		result, err := r.fetcher.DiscoverSeeds(ctx, domain.SeedFetchRequest{
			OrgID:         run.OrgID,
			RunID:         run.ID,
			GoalPrompt:    run.GoalPrompt,
			SeedURLs:      run.SeedURLs,
			TopicKeywords: run.TopicKeywords,
			Blueprint:     blueprint,
			Guardrails:    run.Guardrails,
		})
		if err != nil {
			return err
		}
		seeds = result.Seeds
	}

	nodes := seedsToNodes(run, seeds)
	if len(nodes) > 0 {
		if err := r.store.UpsertNodes(ctx, run.OrgID, nodes); err != nil {
			return err
		}
		_, _ = r.store.IncrementRunCounters(ctx, run.OrgID, run.ID, domain.RunCounterDelta{TotalNodes: len(nodes), QueuedNodes: len(nodes)})
	}
	step := r.writeStep(ctx, run, domain.StepPhaseObserve, "Observe seeds", fmt.Sprintf("discovered %d seeds", len(seeds)), nil, &domain.StepMetrics{
		CandidateCount: len(seeds),
		SelectedCount:  len(nodes),
	})
	_ = step

	if _, err := r.store.TransitionRunStatus(ctx, run.OrgID, run.ID, domain.RunStatusPlanning, domain.RunStatusExploring, nil); err != nil {
		if domain.IsStateConflict(err) {
			return nil
		}
		return err
	}
	r.publishState(ctx, run.OrgID, run.ID)
	return nil
}

// ExecuteReflect evaluates run evidence, records blueprint drift/patch, appends the
// reflect step and CAS reflecting -> terminal.
func (r *Runner) ExecuteReflect(ctx context.Context, orgID, runID string) error {
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return err
	}
	if run.Status.IsTerminal() {
		return nil
	}
	if run.Status != domain.RunStatusReflecting {
		return domain.StateConflict("run is not reflecting")
	}
	run.BudgetUsage.ZeroYieldBatches = r.zeroYieldCount(runID)
	now := r.now()
	evidence := r.collectEvidence(ctx, run)

	blueprint := blueprintOf(run, r.store, ctx)
	if blueprint != nil && r.memory != nil {
		verdict := r.memory.EvaluateDrift(*blueprint, evidence)
		success := evidence.ArticlesDelivered > 0 && !verdict.Drifted
		_, _ = r.store.RecordBlueprintOutcome(ctx, orgID, blueprint.ID, domain.BlueprintOutcome{
			Success:             success,
			ArticlesDelivered:   evidence.ArticlesDelivered,
			ErrorRate:           evidence.ErrorRate,
			ChallengeRate:       evidence.ChallengeRate,
			AverageQualityScore: evidence.AvgQualityScore,
			VerifiedAt:          now,
		})
		proposal, err := r.memory.ProposeBlueprintPatch(ctx, domain.ReflectRequest{
			OrgID:         orgID,
			RunID:         runID,
			Blueprint:     blueprint,
			Evidence:      evidence,
			CurrentConfig: blueprint.Config,
		})
		if err == nil && proposal != nil && proposal.Valid && run.Mode != domain.RunModeDryRun {
			created, createErr := r.store.CreateBlueprintVersion(ctx, &domain.ExplorationBlueprintVersion{
				BlueprintID:     blueprint.ID,
				OrgID:           orgID,
				Status:          domain.BlueprintStatusCandidate,
				SourceRunID:     stringPtr(runID),
				Rationale:       stringPtr(proposal.Rationale),
				EvidenceMetrics: &proposal.EvidenceMetrics,
				Config:          proposal.Config,
				DiffSummary:     &proposal.DiffSummary,
				CreatedByID:     proposal.CreatedByID,
			})
			if createErr == nil && created != nil && evaluatePromotionGate(blueprint.Config.AutoPromote, proposal.EvidenceMetrics) {
				_, _ = r.store.ApproveBlueprintVersion(ctx, orgID, blueprint.ID, created.Version, "system")
			}
		}
	}

	r.writeStep(ctx, run, domain.StepPhaseReflect, "Reflect", fmt.Sprintf("articles=%d delivered=%d errorRate=%.3f", evidence.ArticlesFound, evidence.ArticlesDelivered, evidence.ErrorRate), nil, &domain.StepMetrics{
		ArticlesFound: evidence.ArticlesFound,
	})

	stop, reason := r.guardrails.CheckBeforeStep(run, now)
	finalStatus := domain.RunStatusCompleted
	finalReason := derefString(run.StopReason)
	if stop && isBudgetReason(reason) {
		finalStatus = domain.RunStatusBudgetExhausted
		finalReason = reason
	}
	if run.Guardrails.MaxZeroYieldBatches > 0 && r.zeroYieldCount(runID) >= run.Guardrails.MaxZeroYieldBatches {
		finalReason = "saturated_zero_yield"
	}

	var finalStopReason *string
	if strings.TrimSpace(finalReason) != "" {
		finalStopReason = &finalReason
	}
	updated, err := r.store.TransitionRunStatus(ctx, orgID, runID, domain.RunStatusReflecting, finalStatus, finalStopReason)
	if err != nil {
		if domain.IsStateConflict(err) {
			return nil
		}
		return err
	}
	r.publishDone(ctx, updated)
	return nil
}

// PauseRun moves an active run to paused.
func (r *Runner) PauseRun(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error) {
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return nil, err
	}
	if run.Status.IsTerminal() {
		return nil, domain.StateConflict("run is already terminal")
	}
	if run.Status == domain.RunStatusPaused {
		return run, nil
	}
	return r.store.TransitionRunStatus(ctx, orgID, runID, run.Status, domain.RunStatusPaused, nil)
}

// ResumeRun moves a paused run back to exploring.
func (r *Runner) ResumeRun(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error) {
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return nil, err
	}
	if run.Status != domain.RunStatusPaused {
		return run, nil
	}
	return r.store.TransitionRunStatus(ctx, orgID, runID, domain.RunStatusPaused, domain.RunStatusExploring, nil)
}

// CancelRun moves any non-terminal run to canceled.
func (r *Runner) CancelRun(ctx context.Context, orgID, runID string) (*domain.ExplorationRun, error) {
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return nil, err
	}
	if run.Status.IsTerminal() {
		return run, nil
	}
	reason := "canceled"
	return r.store.TransitionRunStatus(ctx, orgID, runID, run.Status, domain.RunStatusCanceled, &reason)
}

// RetryFailedNodes requeues failed nodes and returns the count. A terminal run is
// moved back to exploring first so the retry pass can actually run.
func (r *Runner) RetryFailedNodes(ctx context.Context, orgID, runID string) (int, error) {
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return 0, err
	}
	if run.Status == domain.RunStatusCanceled || run.Status == domain.RunStatusFailed {
		return 0, domain.StateConflict("run cannot be retried")
	}
	if run.Status != domain.RunStatusExploring {
		if _, err := r.store.TransitionRunStatus(ctx, orgID, runID, run.Status, domain.RunStatusExploring, nil); err != nil {
			return 0, err
		}
	}
	count, err := r.store.RequeueFailedNodes(ctx, orgID, runID)
	if err != nil {
		return 0, err
	}
	if count > 0 && r.queue != nil {
		_ = r.queue.EnqueueRunTick(ctx, domain.EnqueueRunTickRequest{OrgID: orgID, RunID: runID})
	}
	return count, nil
}

// beginReflect transitions an exploring run to reflecting and enqueues the reflect
// job. It is tolerant of a lost CAS race (another worker already advanced).
func (r *Runner) beginReflect(ctx context.Context, run *domain.ExplorationRun, reason string, result domain.StepTickResult) (domain.StepTickResult, error) {
	var stopReason *string
	if strings.TrimSpace(reason) != "" {
		stopReason = &reason
	}
	updated, err := r.store.TransitionRunStatus(ctx, run.OrgID, run.ID, run.Status, domain.RunStatusReflecting, stopReason)
	if err != nil {
		if domain.IsStateConflict(err) {
			latest, getErr := r.store.GetRun(ctx, run.OrgID, run.ID)
			if getErr == nil {
				result.Status = latest.Status
				result.StopReason = latest.StopReason
			}
			return result, nil
		}
		return result, err
	}
	result.Status = updated.Status
	result.StopReason = updated.StopReason
	if r.queue != nil {
		if err := r.queue.EnqueueReflect(ctx, domain.EnqueueReflectRequest{OrgID: run.OrgID, RunID: run.ID}); err == nil {
			result.EnqueuedReflect = true
		}
	}
	r.publishState(ctx, run.OrgID, run.ID)
	return result, nil
}

// hasQueued reports whether the run still has queued nodes.
func (r *Runner) hasQueued(ctx context.Context, orgID, runID string) bool {
	queued := domain.NodeStatusQueued
	nodes, _, err := r.store.ListNodes(ctx, domain.NodeFilter{OrgID: orgID, RunID: runID, Status: &queued, Limit: 1})
	if err != nil {
		return false
	}
	return len(nodes) > 0
}

// collectEvidence builds the run's outcome evidence from its nodes and counters.
func (r *Runner) collectEvidence(ctx context.Context, run *domain.ExplorationRun) domain.RunEvidence {
	evidence := domain.RunEvidence{
		RunID:             run.ID,
		OrgID:             run.OrgID,
		PagesFetched:      run.BudgetUsage.PagesFetched,
		ArticlesFound:     run.Counters.ArticlesFound,
		ArticlesDelivered: run.Counters.ArticlesDelivered,
		ArticlesRejected:  run.Counters.ArticlesRejected,
		FailedNodes:       run.Counters.FailedNodes,
	}
	nodes, _, err := r.store.ListNodes(ctx, domain.NodeFilter{OrgID: run.OrgID, RunID: run.ID})
	if err != nil {
		return evidence
	}
	total := len(nodes)
	failed := 0
	challenges := 0
	qualitySum := 0.0
	qualityCount := 0
	for _, node := range nodes {
		if node.Status == domain.NodeStatusFailed {
			failed++
		}
		if node.HTTPStatus != nil && isChallengeStatus(*node.HTTPStatus) {
			challenges++
		}
		if node.QualityScore != nil {
			qualitySum += *node.QualityScore
			qualityCount++
		}
		if node.DeliveredItemID != nil {
			quality := 0.0
			if node.QualityScore != nil {
				quality = *node.QualityScore
			}
			evidence.DeliveredArticles = append(evidence.DeliveredArticles, domain.EvidenceArticle{
				NodeID:       node.ID,
				URL:          node.URL,
				Title:        derefString(node.Title),
				QualityScore: quality,
				Delivered:    true,
			})
		}
	}
	if total > 0 {
		evidence.ErrorRate = float64(failed) / float64(total)
		evidence.ChallengeRate = float64(challenges) / float64(total)
	}
	if qualityCount > 0 {
		evidence.AvgQualityScore = qualitySum / float64(qualityCount)
	}
	return evidence
}

// writeStep appends a timeline step and publishes it.
func (r *Runner) writeStep(ctx context.Context, run *domain.ExplorationRun, phase domain.StepPhase, title, summary string, decision *domain.StepDecisionPayload, metrics *domain.StepMetrics) *domain.ExplorationStep {
	step := &domain.ExplorationStep{
		RunID:           run.ID,
		OrgID:           run.OrgID,
		Phase:           phase,
		Title:           title,
		Summary:         summary,
		DecisionPayload: decision,
		Metrics:         metrics,
	}
	created, err := r.store.AppendStep(ctx, step)
	if err == nil && created != nil {
		step = created
	}
	r.publishStep(ctx, run.OrgID, step)
	return step
}

// publishStep broadcasts a step event.
func (r *Runner) publishStep(ctx context.Context, orgID string, step *domain.ExplorationStep) {
	if r.events == nil || step == nil {
		return
	}
	_ = r.events.PublishRunEvent(ctx, domain.RunRealtimeEvent{
		Kind:      domain.RunEventKindStep,
		OrgID:     orgID,
		RunID:     step.RunID,
		Step:      step,
		EmittedAt: r.now(),
	})
}

// publishState reloads the run and broadcasts a state event.
func (r *Runner) publishState(ctx context.Context, orgID, runID string) {
	if r.events == nil {
		return
	}
	run, err := r.store.GetRun(ctx, orgID, runID)
	if err != nil {
		return
	}
	now := r.now()
	_ = r.events.PublishRunEvent(ctx, domain.RunRealtimeEvent{
		Kind:  domain.RunEventKindState,
		OrgID: orgID,
		RunID: runID,
		State: &domain.RunStateSnapshot{
			RunID:       runID,
			Status:      run.Status,
			StopReason:  run.StopReason,
			BudgetUsage: run.BudgetUsage,
			Counters:    run.Counters,
			UpdatedAt:   now,
		},
		EmittedAt: now,
	})
}

// publishDone broadcasts a done event.
func (r *Runner) publishDone(ctx context.Context, run *domain.ExplorationRun) {
	if r.events == nil || run == nil {
		return
	}
	_ = r.events.PublishRunEvent(ctx, domain.RunRealtimeEvent{
		Kind:  domain.RunEventKindDone,
		OrgID: run.OrgID,
		RunID: run.ID,
		Done: &domain.RunDoneSnapshot{
			RunID:      run.ID,
			Status:     run.Status,
			StopReason: run.StopReason,
			FinishedAt: run.FinishedAt,
		},
		EmittedAt: r.now(),
	})
}

// recordZeroYield bumps or resets the consecutive zero-yield batch counter.
func (r *Runner) recordZeroYield(runID string, articlesFound int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if articlesFound <= 0 {
		r.zeroYield[runID]++
	} else {
		r.zeroYield[runID] = 0
	}
}

// zeroYieldCount reads the consecutive zero-yield batch counter.
func (r *Runner) zeroYieldCount(runID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.zeroYield[runID]
}

// ---- shared helpers (also used by fetcher.go) ------------------------------

// blueprintOf reloads the run's blueprint, tolerating an absent or failed lookup.
func blueprintOf(run *domain.ExplorationRun, store RunnerStore, ctx context.Context) *domain.ExplorationBlueprint {
	if run.BlueprintID == nil || strings.TrimSpace(*run.BlueprintID) == "" {
		return nil
	}
	blueprint, err := store.GetBlueprint(ctx, run.OrgID, *run.BlueprintID)
	if err != nil {
		return nil
	}
	return blueprint
}

// scopePolicyFor derives the crawl boundary from the guardrails and blueprint.
func scopePolicyFor(blueprint *domain.ExplorationBlueprint, seedHost string, guardrails domain.BudgetGuardrails) extract.ScopePolicy {
	policy := extract.ScopePolicy{SeedHost: seedHost, DomainScope: "registrable_domain"}
	if guardrails.DomainScope == domain.DomainScopeHost {
		policy.DomainScope = "strict_hosts"
	}
	if guardrails.DomainScope == domain.DomainScopeAny {
		policy.SeedHost = ""
	}
	if blueprint != nil {
		policy.ExcludePatterns = blueprint.Config.Scope.ExcludePatterns
	}
	return policy
}

// heuristicRulesFor derives the bilingual heuristic tuning from the blueprint and
// mission keywords.
func heuristicRulesFor(blueprint *domain.ExplorationBlueprint, keywords []string, guardrails domain.BudgetGuardrails) extract.HeuristicRules {
	rules := extract.HeuristicRules{
		PriorityKeywords:     append([]string{}, keywords...),
		FreshnessWindowHours: guardrails.FreshnessWindowHours,
	}
	if blueprint != nil {
		rules.ArticlePatterns = blueprint.Config.Structure.ArticlePatterns
		rules.HubPatterns = blueprint.Config.Structure.HubPatterns
	}
	return rules
}

// seedsToNodes converts seed candidates into queued depth-0 nodes.
func seedsToNodes(run *domain.ExplorationRun, seeds []domain.SeedCandidate) []*domain.ExplorationNode {
	now := time.Now()
	nodes := make([]*domain.ExplorationNode, 0, len(seeds))
	for _, seed := range seeds {
		kind := seed.Kind
		if !kind.Valid() {
			kind = domain.NodeKindSeed
		}
		nodes = append(nodes, &domain.ExplorationNode{
			RunID:          run.ID,
			OrgID:          run.OrgID,
			URL:            seed.URL,
			CanonicalURL:   stringPtr(seed.CanonicalURL),
			URLFingerprint: seed.URLFingerprint,
			Kind:           kind,
			Status:         domain.NodeStatusQueued,
			Depth:          0,
			PriorityScore:  seed.FreshnessScore,
			FreshnessScore: seed.FreshnessScore,
			DiscoveredAt:   now,
		})
	}
	return nodes
}

// nodesFromDecision converts a planner's cluster decisions into child nodes.
func nodesFromDecision(run *domain.ExplorationRun, parent *domain.ExplorationNode, decision *domain.PlanDecision, now time.Time) []*domain.ExplorationNode {
	if decision == nil {
		return nil
	}
	nextDepth := parent.Depth + 1
	nodes := make([]*domain.ExplorationNode, 0, len(decision.ClusterDecisions))
	for _, cluster := range decision.ClusterDecisions {
		if cluster.Action == domain.DecisionActionSkip {
			continue
		}
		kind := cluster.InferredKind
		if !kind.Valid() {
			kind = domain.NodeKindUnknown
		}
		for _, rawURL := range cluster.SelectedURLs {
			canon, ok := extract.CanonicalizeURL(rawURL, parent.URL, nil)
			if !ok {
				continue
			}
			nodes = append(nodes, &domain.ExplorationNode{
				RunID:              run.ID,
				OrgID:              run.OrgID,
				ParentNodeID:       stringPtr(parent.ID),
				URL:                rawURL,
				CanonicalURL:       stringPtr(canon.Canonical),
				URLFingerprint:     canon.Fingerprint,
				Kind:               kind,
				Status:             domain.NodeStatusQueued,
				Depth:              nextDepth,
				ClusterKey:         stringPtr(cluster.ClusterKey),
				PriorityScore:      cluster.Priority,
				DecisionAction:     decisionActionPtr(cluster.Action),
				DecisionSource:     decisionSourcePtr(decision.DecisionSource),
				DecisionReason:     stringPtr(cluster.Reason),
				DecisionConfidence: floatPtr(cluster.Confidence),
				DiscoveredAt:       now,
			})
		}
	}
	return nodes
}

// digestToDomain adapts the extract digest to the domain planner payload.
func digestToDomain(digest extract.PageStructuralDigest) domain.PageDigest {
	out := domain.PageDigest{
		CanonicalURL:      digest.CanonicalURL,
		Title:             digest.Title,
		DetectedLanguage:  digest.DetectedLanguage,
		PlainTextChars:    digest.PlainTextChars,
		LinkCount:         digest.LinkCount,
		LinkDensity:       digest.LinkDensity,
		LikelyPageKind:    nodeKindOrUnknown(digest.LikelyPageKind),
		ChallengeDetected: digest.Challenge.Detected,
		ChallengeReason:   digest.Challenge.Reason,
	}
	for _, cluster := range digest.Clusters {
		summary := domain.LinkClusterSummary{
			ClusterKey:        cluster.ClusterKey,
			PathTemplate:      cluster.PathTemplate,
			InferredKind:      nodeKindOrUnknown(cluster.InferredKind),
			TotalCount:        cluster.TotalCount,
			AvgHeuristicScore: cluster.AvgHeuristicScore,
			AvgFreshnessScore: cluster.AvgFreshnessScore,
		}
		for _, sample := range cluster.TopSamples {
			summary.Samples = append(summary.Samples, domain.ClusterSample{
				URL:            sample.Canon.Raw,
				CanonicalURL:   sample.Canon.Canonical,
				URLFingerprint: sample.Canon.Fingerprint,
				LinkText:       sample.LinkText,
				HeuristicScore: sample.HeuristicScore,
				FreshnessScore: sample.FreshnessScore,
				InferredKind:   nodeKindOrUnknown(sample.InferredKind),
			})
		}
		out.Clusters = append(out.Clusters, summary)
	}
	return out
}

// decisionPayloadOf flattens a PlanDecision into the step payload.
func decisionPayloadOf(decision *domain.PlanDecision) *domain.StepDecisionPayload {
	if decision == nil {
		return nil
	}
	payload := &domain.StepDecisionPayload{
		Source:         decision.DecisionSource,
		StrategyAction: decision.StrategyAction,
		Reason:         decision.DecisionReason,
		Confidence:     decision.Confidence,
		Model:          decision.Model,
	}
	if len(decision.ClusterDecisions) > 0 {
		payload.Action = decision.ClusterDecisions[0].Action
	}
	for _, cluster := range decision.ClusterDecisions {
		payload.TargetClusterKeys = append(payload.TargetClusterKeys, cluster.ClusterKey)
		payload.SelectedURLs = append(payload.SelectedURLs, cluster.SelectedURLs...)
	}
	return payload
}

// budgetRemaining computes the planner's remaining budget view.
func budgetRemaining(run *domain.ExplorationRun) domain.BudgetRemaining {
	return domain.BudgetRemaining{
		Pages:       nonNegative(run.Guardrails.MaxPages - run.BudgetUsage.PagesFetched),
		LLMCalls:    nonNegative(run.Guardrails.MaxLLMCalls - run.BudgetUsage.LLMCallsUsed),
		Tokens:      nonNegative(run.Guardrails.MaxTokens - run.BudgetUsage.TokensUsed),
		TimeSeconds: nonNegative(run.Guardrails.TimeBudgetSeconds - run.BudgetUsage.ElapsedSeconds),
	}
}

// evaluatePromotionGate decides whether a candidate version auto-promotes.
func evaluatePromotionGate(rules domain.AutoPromoteRules, metrics domain.EvidenceMetrics) bool {
	if !rules.Enabled {
		return false
	}
	if metrics.ArticlesDelivered < rules.MinDeliveredArticles {
		return false
	}
	if metrics.AverageQualityScore < rules.MinAverageQualityScore {
		return false
	}
	if metrics.ErrorRate > rules.MaxErrorRate {
		return false
	}
	return true
}

// elapsedDelta returns the additional wall-clock seconds since the last debit.
func elapsedDelta(run *domain.ExplorationRun, now time.Time) int {
	if run.StartedAt == nil {
		return 0
	}
	live := int(now.Sub(*run.StartedAt).Seconds())
	delta := live - run.BudgetUsage.ElapsedSeconds
	if delta < 0 {
		return 0
	}
	return delta
}

// narrowDryRunGuardrails caps a dry run to a safe trial envelope.
func narrowDryRunGuardrails(guardrails domain.BudgetGuardrails) domain.BudgetGuardrails {
	if guardrails.MaxPages > 10 {
		guardrails.MaxPages = 10
	}
	if guardrails.MaxLLMCalls > 3 {
		guardrails.MaxLLMCalls = 3
	}
	if guardrails.TimeBudgetSeconds > 60 {
		guardrails.TimeBudgetSeconds = 60
	}
	return guardrails
}

// isBudgetReason reports whether a stop reason represents an exhausted budget
// (mapping to budget_exhausted) rather than saturation (mapping to completed).
func isBudgetReason(reason string) bool {
	switch reason {
	case "max_pages", "max_llm_calls", "max_tokens", "time_budget":
		return true
	default:
		return false
	}
}

// isChallengeStatus reports whether an HTTP status is an anti-bot challenge.
func isChallengeStatus(status int) bool {
	return status == 403 || status == 429 || status == 503
}

// isChallengeError inspects a crawl error for an anti-bot status.
func isChallengeError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "status code 403") ||
		strings.Contains(text, "status code 429") ||
		strings.Contains(text, "status code 503") ||
		strings.Contains(text, "cloudflare") ||
		strings.Contains(text, "captcha")
}

// toRawLinks converts domain links into extract raw links.
func toRawLinks(links []domain.FetchedLink) []extract.RawLink {
	out := make([]extract.RawLink, 0, len(links))
	for _, link := range links {
		out = append(out, extract.RawLink{
			Href:        link.Href,
			Text:        link.Text,
			Title:       link.Title,
			Group:       link.Group,
			SectionHint: link.SectionHint,
		})
	}
	return out
}

// nodeKindOrUnknown validates a kind string against domain.NodeKinds.
func nodeKindOrUnknown(value string) domain.NodeKind {
	kind := domain.NodeKind(value)
	if kind.Valid() {
		return kind
	}
	return domain.NodeKindUnknown
}

// firstHost returns the host of the first parseable seed URL.
func firstHost(seeds []string) string {
	host, _ := seedHostOrigin(seeds, nil)
	return host
}

// deliverSummary renders a short deliver step summary.
func deliverSummary(outcome domain.DeliverArticleResult) string {
	parts := []string{fmt.Sprintf("delivered=%t", outcome.Delivered)}
	if outcome.AlreadyExists {
		parts = append(parts, "alreadyExists=true")
	}
	if len(outcome.RejectReasons) > 0 {
		parts = append(parts, "rejected="+strings.Join(outcome.RejectReasons, ","))
	}
	return strings.Join(parts, " ")
}

// isHTTPURL reports whether value is an absolute http(s) URL.
func isHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// nonNegative clamps an int to at least zero.
func nonNegative(value int) int {
	if value < 0 {
		return 0
	}
	return value
}

// ---- small pointer/value helpers -------------------------------------------

func stringPtr(value string) *string { return &value }

func intPtr(value int) *int { return &value }

func floatPtr(value float64) *float64 { return &value }

func timePtr(value time.Time) *time.Time { return &value }

func decisionActionPtr(value domain.DecisionAction) *domain.DecisionAction {
	if value == "" {
		return nil
	}
	return &value
}

func decisionSourcePtr(value domain.DecisionSource) *domain.DecisionSource {
	if value == "" {
		return nil
	}
	return &value
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// sortNodesByPriority orders nodes highest priority first, oldest first on a tie.
func sortNodesByPriority(nodes []*domain.ExplorationNode) {
	sort.SliceStable(nodes, func(left, right int) bool {
		if nodes[left].PriorityScore != nodes[right].PriorityScore {
			return nodes[left].PriorityScore > nodes[right].PriorityScore
		}
		return nodes[left].DiscoveredAt.Before(nodes[right].DiscoveredAt)
	})
}
