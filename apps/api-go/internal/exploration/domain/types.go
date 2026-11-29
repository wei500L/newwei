// Package domain defines the strongly typed contract of the Exploration Engine
// V2. It is the single source of truth shared by the Wave 2 planner, engine,
// delivery and queue packages and the MySQL store: entities, status enums,
// budget/counter shapes and the interfaces each downstream package implements.
//
// The package carries no database driver, no network client and no dependency
// on the legacy crawlfrontier packages. JSON columns are modelled with named Go
// structs, never map[string]any or interface{}.
package domain

import "time"

// RunStatus is the lifecycle state of an ExplorationRun. The state machine
// transitions pending -> planning -> exploring -> reflecting -> completed, with
// paused/canceled/failed/budget_exhausted as terminal or suspended branches.
type RunStatus string

const (
	RunStatusPending         RunStatus = "pending"
	RunStatusPlanning        RunStatus = "planning"
	RunStatusExploring       RunStatus = "exploring"
	RunStatusReflecting      RunStatus = "reflecting"
	RunStatusPaused          RunStatus = "paused"
	RunStatusCompleted       RunStatus = "completed"
	RunStatusFailed          RunStatus = "failed"
	RunStatusCanceled        RunStatus = "canceled"
	RunStatusBudgetExhausted RunStatus = "budget_exhausted"
)

// RunStatuses lists every valid run status, used for validation and lookup.
var RunStatuses = []RunStatus{
	RunStatusPending, RunStatusPlanning, RunStatusExploring, RunStatusReflecting,
	RunStatusPaused, RunStatusCompleted, RunStatusFailed, RunStatusCanceled, RunStatusBudgetExhausted,
}

// Valid reports whether the status is one of the declared enum values.
func (s RunStatus) Valid() bool {
	for _, candidate := range RunStatuses {
		if s == candidate {
			return true
		}
	}
	return false
}

// IsTerminal reports whether the run can no longer advance on its own.
func (s RunStatus) IsTerminal() bool {
	switch s {
	case RunStatusCompleted, RunStatusFailed, RunStatusCanceled, RunStatusBudgetExhausted:
		return true
	default:
		return false
	}
}

// RunMode selects the execution envelope. production and dry_run/replay run the
// same engine; dry_run only narrows the budget and skips real external ingestion.
type RunMode string

const (
	RunModeProduction RunMode = "production"
	RunModeDryRun     RunMode = "dry_run"
	RunModeReplay     RunMode = "replay"
)

// RunModes lists every valid run mode.
var RunModes = []RunMode{RunModeProduction, RunModeDryRun, RunModeReplay}

// Valid reports whether the mode is declared.
func (m RunMode) Valid() bool {
	for _, candidate := range RunModes {
		if m == candidate {
			return true
		}
	}
	return false
}

// NodeKind classifies a discovered URL by the role it plays in the site.
type NodeKind string

const (
	NodeKindSeed    NodeKind = "seed"
	NodeKindHub     NodeKind = "hub"
	NodeKindList    NodeKind = "list"
	NodeKindArticle NodeKind = "article"
	NodeKindFeed    NodeKind = "feed"
	NodeKindUnknown NodeKind = "unknown"
)

// NodeKinds lists every valid node kind.
var NodeKinds = []NodeKind{
	NodeKindSeed, NodeKindHub, NodeKindList, NodeKindArticle, NodeKindFeed, NodeKindUnknown,
}

// Valid reports whether the kind is declared.
func (k NodeKind) Valid() bool {
	for _, candidate := range NodeKinds {
		if k == candidate {
			return true
		}
	}
	return false
}

// NodeStatus is the fetch lifecycle of a single ExplorationNode.
type NodeStatus string

const (
	NodeStatusQueued    NodeStatus = "queued"
	NodeStatusFetching  NodeStatus = "fetching"
	NodeStatusCompleted NodeStatus = "completed"
	NodeStatusSkipped   NodeStatus = "skipped"
	NodeStatusFailed    NodeStatus = "failed"
	NodeStatusCanceled  NodeStatus = "canceled"
)

// NodeStatuses lists every valid node status.
var NodeStatuses = []NodeStatus{
	NodeStatusQueued, NodeStatusFetching, NodeStatusCompleted, NodeStatusSkipped, NodeStatusFailed, NodeStatusCanceled,
}

// Valid reports whether the node status is declared.
func (s NodeStatus) Valid() bool {
	for _, candidate := range NodeStatuses {
		if s == candidate {
			return true
		}
	}
	return false
}

// BlueprintStatus tracks a site blueprint's maturity and health. degraded marks a
// site revision drift that forces the next run back to auto-discovery.
type BlueprintStatus string

const (
	BlueprintStatusDraft     BlueprintStatus = "draft"
	BlueprintStatusCandidate BlueprintStatus = "candidate"
	BlueprintStatusActive    BlueprintStatus = "active"
	BlueprintStatusDegraded  BlueprintStatus = "degraded"
	BlueprintStatusArchived  BlueprintStatus = "archived"
)

// BlueprintStatuses lists every valid blueprint status.
var BlueprintStatuses = []BlueprintStatus{
	BlueprintStatusDraft, BlueprintStatusCandidate, BlueprintStatusActive, BlueprintStatusDegraded, BlueprintStatusArchived,
}

// Valid reports whether the blueprint status is declared.
func (s BlueprintStatus) Valid() bool {
	for _, candidate := range BlueprintStatuses {
		if s == candidate {
			return true
		}
	}
	return false
}

// StepPhase is the reasoning phase an ExplorationStep belongs to.
type StepPhase string

const (
	StepPhaseObserve   StepPhase = "observe"
	StepPhasePlan      StepPhase = "plan"
	StepPhaseAct       StepPhase = "act"
	StepPhaseReflect   StepPhase = "reflect"
	StepPhaseDeliver   StepPhase = "deliver"
	StepPhaseGuardrail StepPhase = "guardrail"
)

// StepPhases lists every valid step phase.
var StepPhases = []StepPhase{
	StepPhaseObserve, StepPhasePlan, StepPhaseAct, StepPhaseReflect, StepPhaseDeliver, StepPhaseGuardrail,
}

// Valid reports whether the step phase is declared.
func (p StepPhase) Valid() bool {
	for _, candidate := range StepPhases {
		if p == candidate {
			return true
		}
	}
	return false
}

// DecisionAction is the per-node navigation action chosen by the planner.
type DecisionAction string

const (
	DecisionActionExpand       DecisionAction = "expand"
	DecisionActionFetch        DecisionAction = "fetch"
	DecisionActionSkip         DecisionAction = "skip"
	DecisionActionFocusArticle DecisionAction = "focus_articles"
	DecisionActionExpandHubs   DecisionAction = "expand_hubs"
)

// DecisionSource records whether a decision came from the AI planner or the
// deterministic heuristic fallback.
type DecisionSource string

const (
	DecisionSourceAIPlanner         DecisionSource = "ai_planner"
	DecisionSourceHeuristicFallback DecisionSource = "heuristic_fallback"
	DecisionSourceManual            DecisionSource = "manual"
)

// StrategyAction is the run-level strategy the planner recommends after a batch.
type StrategyAction string

const (
	StrategyActionContinue         StrategyAction = "continue"
	StrategyActionFocusArticles    StrategyAction = "focus_articles"
	StrategyActionExpandHubs       StrategyAction = "expand_hubs"
	StrategyActionBackoffChallenge StrategyAction = "backoff_challenge"
	StrategyActionStopSaturated    StrategyAction = "stop_saturated"
)

// StrategyActions lists every valid strategy action.
var StrategyActions = []StrategyAction{
	StrategyActionContinue, StrategyActionFocusArticles, StrategyActionExpandHubs,
	StrategyActionBackoffChallenge, StrategyActionStopSaturated,
}

// Valid reports whether the strategy action is declared.
func (a StrategyAction) Valid() bool {
	for _, candidate := range StrategyActions {
		if a == candidate {
			return true
		}
	}
	return false
}

// SeedSource records how a seed candidate was discovered.
type SeedSource string

const (
	SeedSourceUser    SeedSource = "user"
	SeedSourceSitemap SeedSource = "sitemap"
	SeedSourceRSS     SeedSource = "rss"
	SeedSourceAuto    SeedSource = "auto"
)

// BudgetUsage is the live resource ledger persisted in ExplorationRun.budgetUsage.
type BudgetUsage struct {
	PagesFetched     int `json:"pagesFetched"`
	LLMCallsUsed     int `json:"llmCallsUsed"`
	TokensUsed       int `json:"tokensUsed"`
	ZeroYieldBatches int `json:"zeroYieldBatches"`
	ElapsedSeconds   int `json:"elapsedSeconds"`
}

// RunCounters is the node-level rolling tally persisted in ExplorationRun.counters.
type RunCounters struct {
	TotalNodes        int `json:"totalNodes"`
	QueuedNodes       int `json:"queuedNodes"`
	CompletedNodes    int `json:"completedNodes"`
	FailedNodes       int `json:"failedNodes"`
	SkippedNodes      int `json:"skippedNodes"`
	ArticlesFound     int `json:"articlesFound"`
	ArticlesDelivered int `json:"articlesDelivered"`
	ArticlesRejected  int `json:"articlesRejected"`
}

// Add applies a delta to every counter field. Used by the store when folding an
// atomic increment into the decoded counters JSON.
func (c RunCounters) Add(delta RunCounterDelta) RunCounters {
	c.TotalNodes += delta.TotalNodes
	c.QueuedNodes += delta.QueuedNodes
	c.CompletedNodes += delta.CompletedNodes
	c.FailedNodes += delta.FailedNodes
	c.SkippedNodes += delta.SkippedNodes
	c.ArticlesFound += delta.ArticlesFound
	c.ArticlesDelivered += delta.ArticlesDelivered
	c.ArticlesRejected += delta.ArticlesRejected
	return c
}

// BudgetRemaining is the planner's view of the budget still available this run.
type BudgetRemaining struct {
	Pages       int `json:"pages"`
	LLMCalls    int `json:"llmCalls"`
	Tokens      int `json:"tokens"`
	TimeSeconds int `json:"timeSeconds"`
}

// EvidenceMetrics captures the outcome evidence attached to a blueprint version.
type EvidenceMetrics struct {
	RunID               string  `json:"runId"`
	PagesFetched        int     `json:"pagesFetched"`
	ArticlesFound       int     `json:"articlesFound"`
	ArticlesDelivered   int     `json:"articlesDelivered"`
	AverageQualityScore float64 `json:"averageQualityScore"`
	ErrorRate           float64 `json:"errorRate"`
	ChallengeRate       float64 `json:"challengeRate"`
}

// BlueprintDiffSummary is the human-readable delta stored on a candidate version.
type BlueprintDiffSummary struct {
	AddedPatterns   []string `json:"addedPatterns"`
	RemovedPatterns []string `json:"removedPatterns"`
	ChangedFields   []string `json:"changedFields"`
	Notes           string   `json:"notes"`
}

// StepDecisionPayload is the structured planner output recorded on a plan step.
type StepDecisionPayload struct {
	Action            DecisionAction `json:"action"`
	Source            DecisionSource `json:"source"`
	StrategyAction    StrategyAction `json:"strategyAction"`
	Reason            string         `json:"reason"`
	Confidence        float64        `json:"confidence"`
	TargetClusterKeys []string       `json:"targetClusterKeys"`
	SelectedURLs      []string       `json:"selectedUrls"`
	FocusNodeIDs      []string       `json:"focusNodeIds"`
	Model             string         `json:"model"`
}

// StepMetrics is the structured numeric outcome recorded on a step.
type StepMetrics struct {
	CandidateCount int `json:"candidateCount"`
	SelectedCount  int `json:"selectedCount"`
	FetchedCount   int `json:"fetchedCount"`
	ArticlesFound  int `json:"articlesFound"`
	LLMCalls       int `json:"llmCalls"`
	TokensUsed     int `json:"tokensUsed"`
	DurationMs     int `json:"durationMs"`
}

// ExplorationBlueprint is a durable record of learned site navigation knowledge.
type ExplorationBlueprint struct {
	ID                  string
	OrgID               string
	Name                string
	Description         *string
	MatchHost           string
	Status              BlueprintStatus
	ActiveVersion       *int
	Config              BlueprintConfig
	ReliabilityScore    float64
	ConsecutiveFailures int
	LastVerifiedAt      *time.Time
	CreatedByID         string
	UpdatedByID         *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ExplorationBlueprintVersion is one immutable candidate/canonical config revision.
type ExplorationBlueprintVersion struct {
	ID              string
	BlueprintID     string
	OrgID           string
	Version         int
	Status          BlueprintStatus
	SourceRunID     *string
	Rationale       *string
	EvidenceMetrics *EvidenceMetrics
	Config          BlueprintConfig
	DiffSummary     *BlueprintDiffSummary
	CreatedByID     string
	ApprovedByID    *string
	ApprovedAt      *time.Time
	CreatedAt       time.Time
}

// ExplorationMission is a reusable goal + guardrails template.
type ExplorationMission struct {
	ID             string
	OrgID          string
	Name           string
	Description    *string
	GoalPrompt     string
	SeedURLs       []string
	TopicKeywords  []string
	BlueprintID    *string
	NewsSourceID   *string
	Guardrails     BudgetGuardrails
	DeliveryPolicy DeliveryPolicy
	IsActive       bool
	CreatedByID    string
	UpdatedByID    *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// ExplorationRun is the first-class lifecycle record of one exploration execution.
type ExplorationRun struct {
	ID                string
	OrgID             string
	MissionID         *string
	BlueprintID       *string
	BlueprintVersion  *int
	Mode              RunMode
	Status            RunStatus
	GoalPrompt        string
	SeedURLs          []string
	TopicKeywords     []string
	Guardrails        BudgetGuardrails
	DeliveryPolicy    DeliveryPolicy
	BudgetUsage       BudgetUsage
	Counters          RunCounters
	PagesFetched      int
	ArticlesFound     int
	ArticlesDelivered int
	LLMCallsUsed      int
	TokensUsed        int
	FailedNodes       int
	StopReason        *string
	LastError         *string
	StartedAt         *time.Time
	FinishedAt        *time.Time
	CreatedByID       string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ExplorationNode is one discovered URL in a run's frontier.
type ExplorationNode struct {
	ID                 string
	RunID              string
	OrgID              string
	ParentNodeID       *string
	URL                string
	CanonicalURL       *string
	URLFingerprint     string
	Kind               NodeKind
	Status             NodeStatus
	Depth              int
	ClusterKey         *string
	Title              *string
	PriorityScore      float64
	FreshnessScore     float64
	QualityScore       *float64
	DecisionAction     *DecisionAction
	DecisionSource     *DecisionSource
	DecisionReason     *string
	DecisionConfidence *float64
	CrawlResultID      *string
	DeliveredItemID    *string
	HTTPStatus         *int
	ContentSnippet     *string
	LastError          *string
	DiscoveredAt       time.Time
	FetchedAt          *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ExplorationStep is one entry in the reasoning timeline of a run.
type ExplorationStep struct {
	ID              string
	RunID           string
	OrgID           string
	Sequence        int
	Phase           StepPhase
	NodeID          *string
	Title           string
	Summary         string
	DecisionPayload *StepDecisionPayload
	Metrics         *StepMetrics
	DurationMs      int
	Error           *string
	CreatedAt       time.Time
}
