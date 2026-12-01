package domain

import (
	"context"
	"time"
)

// Store is the complete MySQL persistence contract implemented by
// internal/exploration/store.MySQLStore. Every method is tenant-scoped: callers
// pass OrgID and the store never returns rows from another org.
type Store interface {
	// Missions
	CreateMission(ctx context.Context, mission *ExplorationMission) (*ExplorationMission, error)
	GetMission(ctx context.Context, orgID, id string) (*ExplorationMission, error)
	ListMissions(ctx context.Context, filter MissionFilter) ([]*ExplorationMission, error)
	UpdateMission(ctx context.Context, mission *ExplorationMission) (*ExplorationMission, error)
	DeleteMission(ctx context.Context, orgID, id string) error

	// Blueprints
	CreateBlueprint(ctx context.Context, blueprint *ExplorationBlueprint) (*ExplorationBlueprint, error)
	GetBlueprint(ctx context.Context, orgID, id string) (*ExplorationBlueprint, error)
	ListBlueprints(ctx context.Context, filter BlueprintFilter) ([]*ExplorationBlueprint, error)
	UpdateBlueprint(ctx context.Context, blueprint *ExplorationBlueprint) (*ExplorationBlueprint, error)
	MatchBlueprintForHost(ctx context.Context, orgID, host string) (*ExplorationBlueprint, error)
	CreateBlueprintVersion(ctx context.Context, version *ExplorationBlueprintVersion) (*ExplorationBlueprintVersion, error)
	ListBlueprintVersions(ctx context.Context, filter BlueprintVersionFilter) ([]*ExplorationBlueprintVersion, error)
	ApproveBlueprintVersion(ctx context.Context, orgID, blueprintID string, version int, approvedByID string) (*ExplorationBlueprint, error)
	RollbackBlueprintVersion(ctx context.Context, orgID, blueprintID string, targetVersion int, actorID string) (*ExplorationBlueprint, error)
	RecordBlueprintOutcome(ctx context.Context, orgID, blueprintID string, outcome BlueprintOutcome) (*ExplorationBlueprint, error)

	// Runs
	CreateRun(ctx context.Context, run *ExplorationRun) (*ExplorationRun, error)
	GetRun(ctx context.Context, orgID, id string) (*ExplorationRun, error)
	ListRuns(ctx context.Context, filter RunFilter) ([]*ExplorationRun, int, error)
	TransitionRunStatus(ctx context.Context, orgID, id string, from, to RunStatus, stopReason *string) (*ExplorationRun, error)
	IncrementRunCounters(ctx context.Context, orgID, id string, delta RunCounterDelta) (*ExplorationRun, error)
	ConsumeBudget(ctx context.Context, orgID, id string, cost BudgetCost) (*ExplorationRun, error)

	// Nodes
	UpsertNodes(ctx context.Context, orgID string, nodes []*ExplorationNode) error
	ClaimQueuedNodes(ctx context.Context, orgID, runID string, limit int) ([]*ExplorationNode, error)
	GetNode(ctx context.Context, orgID, id string) (*ExplorationNode, error)
	UpdateNodeOutcome(ctx context.Context, node *ExplorationNode) (*ExplorationNode, error)
	ListNodes(ctx context.Context, filter NodeFilter) ([]*ExplorationNode, int, error)
	RequeueFailedNodes(ctx context.Context, orgID, runID string) (int, error)

	// Steps
	AppendStep(ctx context.Context, step *ExplorationStep) (*ExplorationStep, error)
	ListSteps(ctx context.Context, filter StepFilter) ([]*ExplorationStep, error)

	// Close releases the underlying pool.
	Close() error
}

// Fetcher abstracts deterministic page and seed retrieval. Implementations must
// never pass LLM extraction parameters to Crawl4AI.
type Fetcher interface {
	DiscoverSeeds(ctx context.Context, req SeedFetchRequest) (SeedFetchResult, error)
	FetchPage(ctx context.Context, req PageFetchRequest) (PageFetchResult, error)
}

// Planner is the context-aware AI planning officer.
type Planner interface {
	PlanStep(ctx context.Context, req PlanStepRequest) (*PlanDecision, error)
}

// MemoryLearner evaluates drift and proposes evidence-gated blueprint updates.
type MemoryLearner interface {
	ProposeBlueprintPatch(ctx context.Context, req ReflectRequest) (*BlueprintPatchProposal, error)
	EvaluateDrift(blueprint ExplorationBlueprint, evidence RunEvidence) DriftVerdict
}

// DeliveryBridge is the quality-gated bridge into itemsingest/newspipeline.
type DeliveryBridge interface {
	DeliverArticle(ctx context.Context, req DeliverArticleRequest) (DeliverArticleResult, error)
	DeliverNodeByID(ctx context.Context, orgID, actorID, nodeID string) (DeliverArticleResult, error)
}

// QueueProducer schedules async run ticks and reflection jobs.
type QueueProducer interface {
	EnqueueRunTick(ctx context.Context, req EnqueueRunTickRequest) error
	EnqueueReflect(ctx context.Context, req EnqueueReflectRequest) error
}

// EventPublisher broadcasts realtime run events to the SSE fan-out.
type EventPublisher interface {
	PublishRunEvent(ctx context.Context, event RunEvent) error
}

// MissionFilter bounds ListMissions. Empty fields mean "no constraint".
type MissionFilter struct {
	OrgID    string
	Search   string
	IsActive *bool
	Limit    int
	Offset   int
}

// BlueprintFilter bounds ListBlueprints.
type BlueprintFilter struct {
	OrgID     string
	Search    string
	Status    *BlueprintStatus
	MatchHost string
	Limit     int
	Offset    int
}

// BlueprintVersionFilter bounds ListBlueprintVersions.
type BlueprintVersionFilter struct {
	OrgID       string
	BlueprintID string
	Status      *BlueprintStatus
}

// RunFilter bounds ListRuns.
type RunFilter struct {
	OrgID     string
	MissionID *string
	Status    *RunStatus
	Mode      *RunMode
	Search    string
	Limit     int
	Offset    int
}

// NodeFilter bounds ListNodes.
type NodeFilter struct {
	OrgID        string
	RunID        string
	Status       *NodeStatus
	Kind         *NodeKind
	ProblemsOnly bool
	Search       string
	Limit        int
	Offset       int
}

// StepFilter bounds ListSteps.
type StepFilter struct {
	OrgID string
	RunID string
	Phase *StepPhase
}

// RunCounterDelta is the incremental counter change folded into a run.
type RunCounterDelta struct {
	TotalNodes        int
	QueuedNodes       int
	CompletedNodes    int
	FailedNodes       int
	SkippedNodes      int
	ArticlesFound     int
	ArticlesDelivered int
	ArticlesRejected  int
	PagesFetched      int
	LLMCallsUsed      int
	TokensUsed        int
}

// BudgetCost is the resource cost of one step, checked against the run guards.
type BudgetCost struct {
	Pages          int
	LLMCalls       int
	Tokens         int
	ElapsedSeconds int
}

// BlueprintOutcome is the health signal recorded after a run touches a blueprint.
type BlueprintOutcome struct {
	Success             bool
	ArticlesDelivered   int
	ErrorRate           float64
	ChallengeRate       float64
	AverageQualityScore float64
	VerifiedAt          time.Time
}

// StartRunRequest asks the engine to start one exploration run.
type StartRunRequest struct {
	OrgID          string
	MissionID      *string
	BlueprintID    *string
	Mode           RunMode
	GoalPrompt     string
	SeedURLs       []string
	TopicKeywords  []string
	Guardrails     BudgetGuardrails
	DeliveryPolicy DeliveryPolicy
	NewsSourceID   *string
	CreatedByID    string
	IdempotencyKey string
}

// StepTickResult reports what a single ExecuteStep call accomplished.
type StepTickResult struct {
	RunID             string
	Status            RunStatus
	StopReason        *string
	Executed          bool
	EnqueuedTick      bool
	EnqueuedReflect   bool
	NodesProcessed    int
	ArticlesDelivered int
}

// SeedCandidate is one discovered seed URL before it becomes a node.
type SeedCandidate struct {
	URL            string
	CanonicalURL   string
	URLFingerprint string
	Host           string
	Kind           NodeKind
	Source         SeedSource
	Title          string
	FreshnessScore float64
}

// SeedFetchRequest asks the fetcher to enumerate initial seeds.
type SeedFetchRequest struct {
	OrgID         string
	RunID         string
	GoalPrompt    string
	SeedURLs      []string
	TopicKeywords []string
	Blueprint     *ExplorationBlueprint
	Guardrails    BudgetGuardrails
}

// SeedFetchResult is the deduplicated seed set for a run.
type SeedFetchResult struct {
	Seeds []SeedCandidate
}

// FetchedLink is one anchor extracted from a fetched page.
type FetchedLink struct {
	Href        string
	Text        string
	Title       string
	Group       string
	SectionHint string
}

// PageFetchRequest asks the fetcher for one deterministic page fetch.
type PageFetchRequest struct {
	OrgID          string
	RunID          string
	NodeID         string
	URL            string
	Depth          int
	RobotsPolicy   RobotsPolicy
	TimeoutSeconds int
}

// PageFetchResult is the raw page payload returned by the fetcher.
type PageFetchResult struct {
	URL         string
	FinalURL    string
	HTTPStatus  int
	Title       string
	Markdown    string
	ContentText string
	Language    string
	HTMLSnippet string
	Links       []FetchedLink
	FetchedAt   time.Time
}

// ClusterSample is one scored candidate kept inside a link cluster.
type ClusterSample struct {
	URL            string
	CanonicalURL   string
	URLFingerprint string
	LinkText       string
	HeuristicScore float64
	FreshnessScore float64
	InferredKind   NodeKind
}

// LinkClusterSummary is a compressed group of similar links shown to the planner.
type LinkClusterSummary struct {
	ClusterKey        string
	PathTemplate      string
	InferredKind      NodeKind
	TotalCount        int
	AvgHeuristicScore float64
	AvgFreshnessScore float64
	Samples           []ClusterSample
}

// PageDigest is the planner-facing structural summary of a fetched page.
type PageDigest struct {
	CanonicalURL      string
	Title             string
	DetectedLanguage  string
	PlainTextChars    int
	LinkCount         int
	LinkDensity       float64
	LikelyPageKind    NodeKind
	ChallengeDetected bool
	ChallengeReason   string
	Clusters          []LinkClusterSummary
}

// PlanStepRequest is the input to one planner decision.
type PlanStepRequest struct {
	OrgID           string
	RunID           string
	NodeID          *string
	PageURL         string
	Depth           int
	GoalPrompt      string
	TopicKeywords   []string
	RemainingBudget BudgetRemaining
	Digest          PageDigest
}

// ClusterDecision is the planner's verdict for a single link cluster.
type ClusterDecision struct {
	ClusterKey   string
	Action       DecisionAction
	InferredKind NodeKind
	Priority     float64
	SelectedURLs []string
	Reason       string
	Confidence   float64
}

// PlanDecision is the planner's full output for a step.
type PlanDecision struct {
	StrategyAction   StrategyAction
	ClusterDecisions []ClusterDecision
	DecisionSource   DecisionSource
	DecisionReason   string
	Confidence       float64
	TokensUsed       int
	Model            string
	LatencyMs        int
}

// EvidenceArticle is one delivered/rejected article in run evidence.
type EvidenceArticle struct {
	NodeID       string
	URL          string
	Title        string
	QualityScore float64
	Delivered    bool
}

// ClusterHitRate aggregates how productive a cluster was during a run.
type ClusterHitRate struct {
	ClusterKey string
	Total      int
	Hit        int
	HitRate    float64
}

// RunEvidence is the measured outcome of a run used for memory learning.
type RunEvidence struct {
	RunID             string
	OrgID             string
	PagesFetched      int
	ArticlesFound     int
	ArticlesDelivered int
	ArticlesRejected  int
	FailedNodes       int
	ErrorRate         float64
	ChallengeRate     float64
	AvgQualityScore   float64
	DeliveredArticles []EvidenceArticle
	FailedNodeURLs    []string
	ClusterHitRates   []ClusterHitRate
}

// ReflectRequest is the input to blueprint patch proposal.
type ReflectRequest struct {
	OrgID         string
	RunID         string
	Blueprint     *ExplorationBlueprint
	Evidence      RunEvidence
	CurrentConfig BlueprintConfig
}

// BlueprintPatchProposal is a candidate blueprint config change.
type BlueprintPatchProposal struct {
	BlueprintID     string
	SourceRunID     string
	Rationale       string
	Config          BlueprintConfig
	DiffSummary     BlueprintDiffSummary
	EvidenceMetrics EvidenceMetrics
	Confidence      float64
	CreatedByID     string
	// Valid reports whether the proposal carries a usable config change.
	Valid bool
}

// AutoPromotePolicy gates automatic promotion of a candidate version.
type AutoPromotePolicy struct {
	Enabled              bool
	MinArticlesDelivered int
	MinQualityScore      float64
	MaxErrorRate         float64
	MaxChallengeRate     float64
}

// PromotionVerdict is the automatic promotion decision.
type PromotionVerdict struct {
	Promote bool
	Reasons []string
}

// DriftVerdict is the site-revision drift decision for an active blueprint.
type DriftVerdict struct {
	Drifted             bool
	Reasons             []string
	ConsecutiveFailures int
	SuggestedStatus     BlueprintStatus
}

// ExtractedArticle is a quality-gated article candidate for delivery.
type ExtractedArticle struct {
	URL          string
	CanonicalURL string
	Title        string
	ContentText  string
	Markdown     string
	Language     string
	PublishedAt  *time.Time
	LinkDensity  float64
	NodeID       string
}

// ArticleQualityReport is the quality gate outcome for one article.
type ArticleQualityReport struct {
	Score          float64
	Passed         bool
	EffectiveChars int
	RejectReasons  []string
}

// DeliverArticleRequest asks the delivery bridge to gate and ingest one article.
type DeliverArticleRequest struct {
	OrgID   string
	RunID   string
	NodeID  string
	ActorID string
	Policy  DeliveryPolicy
	Article ExtractedArticle
	DryRun  bool
	Force   bool
}

// DeliverArticleResult reports the delivery outcome for one article/node.
type DeliverArticleResult struct {
	NodeID        string
	Delivered     bool
	AlreadyExists bool
	ItemID        *string
	QualityScore  float64
	RejectReasons []string
}

// EnqueueRunTickRequest schedules the next step tick for a run.
type EnqueueRunTickRequest struct {
	OrgID string
	RunID string
	Delay time.Duration
}

// EnqueueReflectRequest schedules the reflection phase for a run.
type EnqueueReflectRequest struct {
	OrgID string
	RunID string
}

// RunEventKind is the SSE event selector.
type RunEventKind string

const (
	RunEventKindStep  RunEventKind = "step"
	RunEventKindState RunEventKind = "state"
	RunEventKindDone  RunEventKind = "done"
)

// RunStateSnapshot is the payload of a "state" event.
type RunStateSnapshot struct {
	RunID       string      `json:"runId"`
	Status      RunStatus   `json:"status"`
	StopReason  *string     `json:"stopReason"`
	BudgetUsage BudgetUsage `json:"budgetUsage"`
	Counters    RunCounters `json:"counters"`
	UpdatedAt   time.Time   `json:"updatedAt"`
}

// RunDoneSnapshot is the payload of a "done" event.
type RunDoneSnapshot struct {
	RunID      string     `json:"runId"`
	Status     RunStatus  `json:"status"`
	StopReason *string    `json:"stopReason"`
	FinishedAt *time.Time `json:"finishedAt"`
}

// RunRealtimeEvent is the strongly typed envelope broadcast over Redis Pub/Sub
// and consumed by the SSE handler. Exactly one payload field is populated per Kind.
type RunRealtimeEvent struct {
	Kind      RunEventKind      `json:"kind"`
	OrgID     string            `json:"orgId"`
	RunID     string            `json:"runId"`
	Step      *ExplorationStep  `json:"step,omitempty"`
	State     *RunStateSnapshot `json:"state,omitempty"`
	Done      *RunDoneSnapshot  `json:"done,omitempty"`
	EmittedAt time.Time         `json:"emittedAt"`
}

// RunEvent is an alias so publishers and subscribers share one envelope type.
type RunEvent = RunRealtimeEvent
