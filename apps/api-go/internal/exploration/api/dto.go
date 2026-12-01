// Package api is the Wave 3A production edge of the Exploration Engine V2: the
// REST handlers, strongly typed request/response DTOs and the SSE stream that the
// /admin/ops/exploration console calls.
//
// The field names in this file are the locked contract in
// docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md section 3 and the
// merged frontend mirror at
// apps/web/app/(app)/admin/ops/exploration/exploration.types.ts. Every timestamp
// is an RFC3339 millisecond UTC string, every read/write is scoped by the
// authenticated identity's orgId, and a resource that does not belong to that
// tenant is indistinguishable from a missing one (404). The DTOs are deliberately
// separate from internal/exploration/domain: the domain structs carry the
// persistence shape, while these structs pin the exact JSON the console reads.
package api

import (
	"time"

	"github.com/wei500L/newwei/apps/api-go/internal/exploration/domain"
)

// timeLayout is the RFC3339 millisecond UTC layout every timestamp field uses
// (Date.prototype.toISOString() equivalent).
const timeLayout = "2006-01-02T15:04:05.000Z"

// formatTime renders a non-nil time as the contract timestamp. A nil pointer
// renders as null through the *string fields that carry it.
func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// formatTimePtr renders an optional time, returning nil for a nil or zero value
// so an unset lifecycle column serializes as JSON null.
func formatTimePtr(t *time.Time) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	formatted := formatTime(*t)
	return &formatted
}

// stringOrNil returns nil for an empty string, otherwise a pointer to it. It maps
// the domain's non-null string columns onto the contract's string|null fields.
func stringOrNil(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// ---- Response DTOs ---------------------------------------------------------

// ExplorationMissionDTO is the mission summary/record the console renders.
type ExplorationMissionDTO struct {
	ID               string                  `json:"id"`
	Name             *string                 `json:"name"`
	GoalPrompt       string                  `json:"goalPrompt"`
	SeedURLs         []string                `json:"seedUrls"`
	TopicKeywords    []string                `json:"topicKeywords"`
	BudgetGuardrails domain.BudgetGuardrails `json:"budgetGuardrails"`
	DeliveryPolicy   domain.DeliveryPolicy   `json:"deliveryPolicy"`
	IsActive         bool                    `json:"isActive"`
	LastRunID        *string                 `json:"lastRunId"`
	CreatedAt        string                  `json:"createdAt"`
	UpdatedAt        string                  `json:"updatedAt"`
}

// ExplorationRunDTO is the run summary used by list/state responses.
type ExplorationRunDTO struct {
	ID               string                  `json:"id"`
	MissionID        *string                 `json:"missionId"`
	Mode             domain.RunMode          `json:"mode"`
	Status           domain.RunStatus        `json:"status"`
	StopReason       *string                 `json:"stopReason"`
	GoalPrompt       *string                 `json:"goalPrompt"`
	SeedURLs         []string                `json:"seedUrls"`
	BudgetGuardrails domain.BudgetGuardrails `json:"budgetGuardrails"`
	DeliveryPolicy   domain.DeliveryPolicy   `json:"deliveryPolicy"`
	BudgetUsage      domain.BudgetUsage      `json:"budgetUsage"`
	Counters         domain.RunCounters      `json:"counters"`
	CreatedAt        string                  `json:"createdAt"`
	UpdatedAt        string                  `json:"updatedAt"`
	StartedAt        *string                 `json:"startedAt"`
	FinishedAt       *string                 `json:"finishedAt"`
}

// ExplorationRunDetailDTO adds the last error to the run summary.
type ExplorationRunDetailDTO struct {
	ExplorationRunDTO
	LastError *string `json:"lastError"`
}

// ExplorationNodeDTO is one discovered frontier node as the console sees it.
type ExplorationNodeDTO struct {
	ID              string            `json:"id"`
	RunID           string            `json:"runId"`
	ParentID        *string           `json:"parentId"`
	Kind            domain.NodeKind   `json:"kind"`
	Status          domain.NodeStatus `json:"status"`
	URL             string            `json:"url"`
	Title           *string           `json:"title"`
	Depth           int               `json:"depth"`
	DecisionSource  string            `json:"decisionSource"`
	Confidence      *float64          `json:"confidence"`
	ClusterLabel    *string           `json:"clusterLabel"`
	IsProblem       bool              `json:"isProblem"`
	ErrorKind       *string           `json:"errorKind"`
	HTTPStatus      *int              `json:"httpStatus"`
	DeliveredItemID *string           `json:"deliveredItemId"`
	QualityScore    *float64          `json:"qualityScore"`
	DiscoveredAt    string            `json:"discoveredAt"`
}

// ExplorationStepDTO is one entry in the reasoning timeline. action is the
// run-level strategy recorded on the step (nullable when the step is not a plan
// decision); decisionSource is normalized to the console enum (ai / rule /
// heuristic_fallback).
type ExplorationStepDTO struct {
	ID             string           `json:"id"`
	RunID          string           `json:"runId"`
	Sequence       int              `json:"sequence"`
	Phase          domain.StepPhase `json:"phase"`
	Action         *string          `json:"action"`
	DecisionSource string           `json:"decisionSource"`
	Rationale      string           `json:"rationale"`
	TokensUsed     int              `json:"tokensUsed"`
	LatencyMS      int              `json:"latencyMs"`
	CreatedAt      string           `json:"createdAt"`
}

// ExplorationBlueprintDTO is a blueprint summary row.
type ExplorationBlueprintDTO struct {
	ID               string                 `json:"id"`
	MatchHost        string                 `json:"matchHost"`
	Name             *string                `json:"name"`
	Status           domain.BlueprintStatus `json:"status"`
	ReliabilityScore float64                `json:"reliabilityScore"`
	ActiveVersion    *int                   `json:"activeVersion"`
	LatestVersion    *int                   `json:"latestVersion"`
	CandidateVersion *int                   `json:"candidateVersion"`
	UpdatedAt        string                 `json:"updatedAt"`
	CreatedAt        string                 `json:"createdAt"`
}

// ExplorationBlueprintVersionDTO is one blueprint version revision.
type ExplorationBlueprintVersionDTO struct {
	Version          int                    `json:"version"`
	Status           domain.BlueprintStatus `json:"status"`
	DiffSummary      string                 `json:"diffSummary"`
	ReliabilityScore float64                `json:"reliabilityScore"`
	ArticleLift      *float64               `json:"articleLift"`
	NoiseReduction   *float64               `json:"noiseReduction"`
	CreatedAt        string                 `json:"createdAt"`
	PromotedAt       *string                `json:"promotedAt"`
}

// ExplorationBlueprintDetailDTO embeds the summary and adds the version history.
type ExplorationBlueprintDetailDTO struct {
	ExplorationBlueprintDTO
	Versions []ExplorationBlueprintVersionDTO `json:"versions"`
}

// DeliverNodeResponse is the manual single-article delivery result.
type DeliverNodeResponse struct {
	NodeID        string   `json:"nodeId"`
	Delivered     bool     `json:"delivered"`
	AlreadyExists bool     `json:"alreadyExists"`
	ItemID        *string  `json:"itemId"`
	QualityScore  *float64 `json:"qualityScore"`
	RejectReasons []string `json:"rejectReasons"`
}

// RetryFailedRunResponse is the retry-failed response envelope.
type RetryFailedRunResponse struct {
	RetriedCount int               `json:"retriedCount"`
	Run          ExplorationRunDTO `json:"run"`
}

// ListMissionsResponse is the GET /missions envelope.
type ListMissionsResponse struct {
	Items []ExplorationMissionDTO `json:"items"`
}

// ListRunsResponse is the GET /runs envelope.
type ListRunsResponse struct {
	Items []ExplorationRunDTO `json:"items"`
	Total int                 `json:"total"`
}

// ListNodesResponse is the GET /runs/:id/nodes envelope.
type ListNodesResponse struct {
	Items []ExplorationNodeDTO `json:"items"`
	Total int                  `json:"total"`
}

// ListStepsResponse is the GET /runs/:id/steps envelope.
type ListStepsResponse struct {
	Items []ExplorationStepDTO `json:"items"`
}

// ListBlueprintsResponse is the GET /blueprints envelope.
type ListBlueprintsResponse struct {
	Items []ExplorationBlueprintDTO `json:"items"`
}

// ---- Request DTOs ----------------------------------------------------------

// partialBudgetGuardrails mirrors the console's Partial<BudgetGuardrailsDTO>.
// Pointer fields distinguish "omitted" (keep the base value) from an explicit
// zero so a mission budget is merged, never silently reset.
type partialBudgetGuardrails struct {
	MaxPages             *int    `json:"maxPages"`
	MaxDepth             *int    `json:"maxDepth"`
	MaxLLMCalls          *int    `json:"maxLlmCalls"`
	MaxTokens            *int    `json:"maxTokens"`
	MaxZeroYieldBatches  *int    `json:"maxZeroYieldBatches"`
	MaxConcurrency       *int    `json:"maxConcurrency"`
	TimeBudgetSeconds    *int    `json:"timeBudgetSeconds"`
	DomainScope          *string `json:"domainScope"`
	RobotsPolicy         *string `json:"robotsPolicy"`
	FreshnessWindowHours *int    `json:"freshnessWindowHours"`
}

// apply overlays the provided fields onto base and returns the merged value.
func (p *partialBudgetGuardrails) apply(base domain.BudgetGuardrails) domain.BudgetGuardrails {
	if p == nil {
		return base
	}
	if p.MaxPages != nil {
		base.MaxPages = *p.MaxPages
	}
	if p.MaxDepth != nil {
		base.MaxDepth = *p.MaxDepth
	}
	if p.MaxLLMCalls != nil {
		base.MaxLLMCalls = *p.MaxLLMCalls
	}
	if p.MaxTokens != nil {
		base.MaxTokens = *p.MaxTokens
	}
	if p.MaxZeroYieldBatches != nil {
		base.MaxZeroYieldBatches = *p.MaxZeroYieldBatches
	}
	if p.MaxConcurrency != nil {
		base.MaxConcurrency = *p.MaxConcurrency
	}
	if p.TimeBudgetSeconds != nil {
		base.TimeBudgetSeconds = *p.TimeBudgetSeconds
	}
	if p.FreshnessWindowHours != nil {
		base.FreshnessWindowHours = *p.FreshnessWindowHours
	}
	if p.DomainScope != nil {
		base.DomainScope = domain.DomainScope(*p.DomainScope)
	}
	if p.RobotsPolicy != nil {
		base.RobotsPolicy = domain.RobotsPolicy(*p.RobotsPolicy)
	}
	return base
}

// partialDeliveryPolicy mirrors Partial<DeliveryPolicyDTO>. AutoIngestToItems
// stays true unless the caller explicitly sends false.
type partialDeliveryPolicy struct {
	AutoIngestToItems      *bool    `json:"autoIngestToItems"`
	MinArticleQualityScore *float64 `json:"minArticleQualityScore"`
	MinContentChars        *int     `json:"minContentChars"`
	RequireTitle           *bool    `json:"requireTitle"`
	NewsSourceID           *string  `json:"newsSourceId"`
}

// apply overlays the provided fields onto base and returns the merged value.
func (p *partialDeliveryPolicy) apply(base domain.DeliveryPolicy) domain.DeliveryPolicy {
	if p == nil {
		return base
	}
	if p.AutoIngestToItems != nil {
		base.AutoIngestToItems = *p.AutoIngestToItems
	}
	if p.MinArticleQualityScore != nil {
		base.MinArticleQualityScore = *p.MinArticleQualityScore
	}
	if p.MinContentChars != nil {
		base.MinContentChars = *p.MinContentChars
	}
	if p.RequireTitle != nil {
		base.RequireTitle = *p.RequireTitle
	}
	if p.NewsSourceID != nil {
		base.NewsSourceID = p.NewsSourceID
	}
	return base
}

// CreateMissionRequest is the POST /missions body.
type CreateMissionRequest struct {
	Name             *string                  `json:"name"`
	GoalPrompt       string                   `json:"goalPrompt"`
	SeedURLs         []string                 `json:"seedUrls"`
	TopicKeywords    []string                 `json:"topicKeywords"`
	BudgetGuardrails *partialBudgetGuardrails `json:"budgetGuardrails"`
	DeliveryPolicy   *partialDeliveryPolicy   `json:"deliveryPolicy"`
}

// UpdateMissionRequest is the PATCH /missions/:id body. Every field is optional.
type UpdateMissionRequest struct {
	Name             *string                  `json:"name"`
	GoalPrompt       *string                  `json:"goalPrompt"`
	SeedURLs         *[]string                `json:"seedUrls"`
	TopicKeywords    *[]string                `json:"topicKeywords"`
	BudgetGuardrails *partialBudgetGuardrails `json:"budgetGuardrails"`
	DeliveryPolicy   *partialDeliveryPolicy   `json:"deliveryPolicy"`
	IsActive         *bool                    `json:"isActive"`
}

// TriggerMissionRunRequest is the POST /missions/:id/run body.
type TriggerMissionRunRequest struct {
	Mode             string                   `json:"mode"`
	BudgetGuardrails *partialBudgetGuardrails `json:"budgetGuardrails"`
}

// CreateAdHocRunRequest is the POST /runs body.
type CreateAdHocRunRequest struct {
	Mode             string                   `json:"mode"`
	GoalPrompt       string                   `json:"goalPrompt"`
	SeedURLs         []string                 `json:"seedUrls"`
	TopicKeywords    []string                 `json:"topicKeywords"`
	BudgetGuardrails *partialBudgetGuardrails `json:"budgetGuardrails"`
	DeliveryPolicy   *partialDeliveryPolicy   `json:"deliveryPolicy"`
}

// CreateBlueprintRequest is the POST /blueprints body.
type CreateBlueprintRequest struct {
	MatchHost string  `json:"matchHost"`
	Name      *string `json:"name"`
}

// UpdateBlueprintRequest is the PATCH /blueprints/:id body.
type UpdateBlueprintRequest struct {
	Name *string `json:"name"`
}

// ---- Domain -> DTO conversions --------------------------------------------

// toMissionDTO projects a mission row onto the console contract.
func toMissionDTO(mission *domain.ExplorationMission) ExplorationMissionDTO {
	return ExplorationMissionDTO{
		ID:               mission.ID,
		Name:             stringOrNil(mission.Name),
		GoalPrompt:       mission.GoalPrompt,
		SeedURLs:         nonNilStrings(mission.SeedURLs),
		TopicKeywords:    nonNilStrings(mission.TopicKeywords),
		BudgetGuardrails: mission.Guardrails,
		DeliveryPolicy:   mission.DeliveryPolicy,
		IsActive:         mission.IsActive,
		LastRunID:        nil,
		CreatedAt:        formatTime(mission.CreatedAt),
		UpdatedAt:        formatTime(mission.UpdatedAt),
	}
}

// toRunDTO projects a run row onto the console contract.
func toRunDTO(run *domain.ExplorationRun) ExplorationRunDTO {
	return ExplorationRunDTO{
		ID:               run.ID,
		MissionID:        run.MissionID,
		Mode:             run.Mode,
		Status:           run.Status,
		StopReason:       run.StopReason,
		GoalPrompt:       stringOrNil(run.GoalPrompt),
		SeedURLs:         nonNilStrings(run.SeedURLs),
		BudgetGuardrails: run.Guardrails,
		DeliveryPolicy:   run.DeliveryPolicy,
		BudgetUsage:      run.BudgetUsage,
		Counters:         run.Counters,
		CreatedAt:        formatTime(run.CreatedAt),
		UpdatedAt:        formatTime(run.UpdatedAt),
		StartedAt:        formatTimePtr(run.StartedAt),
		FinishedAt:       formatTimePtr(run.FinishedAt),
	}
}

// toRunDetailDTO extends the run summary with the last error.
func toRunDetailDTO(run *domain.ExplorationRun) ExplorationRunDetailDTO {
	return ExplorationRunDetailDTO{ExplorationRunDTO: toRunDTO(run), LastError: run.LastError}
}

// toNodeDTO projects a node row onto the console contract.
func toNodeDTO(node *domain.ExplorationNode) ExplorationNodeDTO {
	dto := ExplorationNodeDTO{
		ID:              node.ID,
		RunID:           node.RunID,
		ParentID:        node.ParentNodeID,
		Kind:            node.Kind,
		Status:          node.Status,
		URL:             node.URL,
		Title:           node.Title,
		Depth:           node.Depth,
		DecisionSource:  mapDecisionSource(node.DecisionSource),
		Confidence:      node.DecisionConfidence,
		ClusterLabel:    node.ClusterKey,
		HTTPStatus:      node.HTTPStatus,
		DeliveredItemID: node.DeliveredItemID,
		QualityScore:    node.QualityScore,
		DiscoveredAt:    formatTime(node.DiscoveredAt),
	}
	dto.IsProblem = node.Status == domain.NodeStatusFailed || node.Status == domain.NodeStatusSkipped ||
		node.LastError != nil || (node.HTTPStatus != nil && *node.HTTPStatus >= 400)
	if node.Status == domain.NodeStatusFailed {
		kind := "fetch_failed"
		dto.ErrorKind = &kind
	}
	return dto
}

// toStepDTO projects a reasoning step onto the console contract.
func toStepDTO(step *domain.ExplorationStep) ExplorationStepDTO {
	dto := ExplorationStepDTO{
		ID:             step.ID,
		RunID:          step.RunID,
		Sequence:       step.Sequence,
		Phase:          step.Phase,
		DecisionSource: mapDecisionSource(nil),
		Rationale:      step.Summary,
		LatencyMS:      step.DurationMs,
		CreatedAt:      formatTime(step.CreatedAt),
	}
	if dto.Rationale == "" {
		dto.Rationale = step.Title
	}
	if step.DecisionPayload != nil {
		if step.DecisionPayload.StrategyAction != "" {
			action := string(step.DecisionPayload.StrategyAction)
			dto.Action = &action
		}
		dto.DecisionSource = mapDecisionSource(&step.DecisionPayload.Source)
		if step.DecisionPayload.Reason != "" {
			dto.Rationale = step.DecisionPayload.Reason
		}
	}
	if step.Metrics != nil {
		dto.TokensUsed = step.Metrics.TokensUsed
		if dto.LatencyMS == 0 {
			dto.LatencyMS = step.Metrics.DurationMs
		}
	}
	return dto
}

// toBlueprintDTO projects a blueprint and its version history onto the summary
// contract, deriving latest and candidate versions from the version rows.
func toBlueprintDTO(blueprint *domain.ExplorationBlueprint, versions []*domain.ExplorationBlueprintVersion) ExplorationBlueprintDTO {
	dto := ExplorationBlueprintDTO{
		ID:               blueprint.ID,
		MatchHost:        blueprint.MatchHost,
		Name:             stringOrNil(blueprint.Name),
		Status:           blueprint.Status,
		ReliabilityScore: blueprint.ReliabilityScore,
		ActiveVersion:    blueprint.ActiveVersion,
		UpdatedAt:        formatTime(blueprint.UpdatedAt),
		CreatedAt:        formatTime(blueprint.CreatedAt),
	}
	for _, version := range versions {
		if dto.LatestVersion == nil || version.Version > *dto.LatestVersion {
			latest := version.Version
			dto.LatestVersion = &latest
		}
		if version.Status == domain.BlueprintStatusCandidate {
			if dto.CandidateVersion == nil || version.Version > *dto.CandidateVersion {
				candidate := version.Version
				dto.CandidateVersion = &candidate
			}
		}
	}
	return dto
}

// toBlueprintDetailDTO projects a blueprint plus its full version history.
func toBlueprintDetailDTO(blueprint *domain.ExplorationBlueprint, versions []*domain.ExplorationBlueprintVersion) ExplorationBlueprintDetailDTO {
	versionDTOs := make([]ExplorationBlueprintVersionDTO, 0, len(versions))
	for _, version := range versions {
		versionDTOs = append(versionDTOs, toBlueprintVersionDTO(version))
	}
	return ExplorationBlueprintDetailDTO{
		ExplorationBlueprintDTO: toBlueprintDTO(blueprint, versions),
		Versions:                versionDTOs,
	}
}

// toBlueprintVersionDTO projects one blueprint version row.
func toBlueprintVersionDTO(version *domain.ExplorationBlueprintVersion) ExplorationBlueprintVersionDTO {
	dto := ExplorationBlueprintVersionDTO{
		Version:     version.Version,
		Status:      version.Status,
		DiffSummary: "",
		CreatedAt:   formatTime(version.CreatedAt),
		PromotedAt:  formatTimePtr(version.ApprovedAt),
	}
	if version.DiffSummary != nil {
		dto.DiffSummary = version.DiffSummary.Notes
	}
	if version.EvidenceMetrics != nil {
		dto.ReliabilityScore = version.EvidenceMetrics.AverageQualityScore
	}
	return dto
}

// toDeliverNodeResponse projects a delivery result.
func toDeliverNodeResponse(result domain.DeliverArticleResult) DeliverNodeResponse {
	quality := result.QualityScore
	return DeliverNodeResponse{
		NodeID:        result.NodeID,
		Delivered:     result.Delivered,
		AlreadyExists: result.AlreadyExists,
		ItemID:        result.ItemID,
		QualityScore:  &quality,
		RejectReasons: nonNilStrings(result.RejectReasons),
	}
}

// mapDecisionSource normalizes the domain decision source onto the console enum.
// The console uses ai / rule / heuristic_fallback; the domain records
// ai_planner / manual / heuristic_fallback. A nil source defaults to the
// heuristic fallback so the field is always populated.
func mapDecisionSource(source *domain.DecisionSource) string {
	if source == nil {
		return "heuristic_fallback"
	}
	switch *source {
	case domain.DecisionSourceAIPlanner:
		return "ai"
	case domain.DecisionSourceManual:
		return "rule"
	case domain.DecisionSourceHeuristicFallback:
		return "heuristic_fallback"
	default:
		return "heuristic_fallback"
	}
}

// nonNilStrings returns a non-nil slice so the JSON is [] rather than null.
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
