/**
 * EXPLORE-WEB-001 domain contract.
 *
 * These types are the single front-end mirror of the REST + SSE contract locked
 * in `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md` section 3.
 * Field names stay camelCase and every timestamp is an RFC3339 (millisecond,
 * UTC) string. Do not rename a field here without changing the Go DTOs in
 * `apps/api-go/internal/exploration/api`; the two sides are developed in
 * parallel against the same contract.
 */

/** How a run is executed. `dry_run` and `replay` share the production engine. */
export enum ExplorationRunMode {
  Production = "production",
  DryRun = "dry_run",
  Replay = "replay",
}

/** Lifecycle of an `ExplorationRun`; `paused` is a reversible detour. */
export enum ExplorationRunStatus {
  Pending = "pending",
  Planning = "planning",
  Exploring = "exploring",
  Reflecting = "reflecting",
  Completed = "completed",
  Failed = "failed",
  Canceled = "canceled",
  BudgetExhausted = "budget_exhausted",
  Paused = "paused",
}

/** The five Observe → Plan → Act → Reflect → Deliver reasoning phases. */
export enum ExplorationStepPhase {
  Observe = "observe",
  Plan = "plan",
  Act = "act",
  Reflect = "reflect",
  Deliver = "deliver",
}

/** Strategy action chosen for a planning step. */
export enum ExplorationStrategyAction {
  Continue = "continue",
  FocusArticles = "focus_articles",
  ExpandHubs = "expand_hubs",
  BackoffChallenge = "backoff_challenge",
  StopSaturated = "stop_saturated",
}

/** Which subsystem produced a decision: AI, deterministic fallback, or a rule. */
export enum ExplorationDecisionSource {
  Ai = "ai",
  HeuristicFallback = "heuristic_fallback",
  Rule = "rule",
}

/** Structural role of a discovered node. */
export enum ExplorationNodeKind {
  Seed = "seed",
  Hub = "hub",
  List = "list",
  Article = "article",
}

/** Fetch outcome of a discovered node. */
export enum ExplorationNodeStatus {
  Queued = "queued",
  Completed = "completed",
  Failed = "failed",
  Skipped = "skipped",
}

/** Learning lifecycle of a site blueprint memory version. */
export enum ExplorationBlueprintStatus {
  Active = "active",
  Candidate = "candidate",
  Degraded = "degraded",
}

/** Preset budget guardrail tiers exposed by the mission launcher. */
export enum ExplorationBudgetPreset {
  Light = "light",
  Standard = "standard",
  Deep = "deep",
}

/** Domain scoping strategy for link following. */
export enum ExplorationDomainScope {
  RegistrableDomain = "registrable_domain",
  Subdomain = "subdomain",
  ExactHost = "exact_host",
}

/** robots.txt handling policy. */
export enum ExplorationRobotsPolicy {
  Respect = "respect",
  Ignore = "ignore",
}

export interface BudgetGuardrailsDTO {
  maxPages: number;
  maxDepth: number;
  maxLlmCalls: number;
  maxTokens: number;
  maxZeroYieldBatches: number;
  maxConcurrency: number;
  timeBudgetSeconds: number;
  domainScope: ExplorationDomainScope;
  robotsPolicy: ExplorationRobotsPolicy;
  freshnessWindowHours: number;
}

export interface DeliveryPolicyDTO {
  /** When true (the default), qualified articles are ingested into the news pipeline. */
  autoIngestToItems: boolean;
  minArticleQualityScore: number;
  minContentChars: number;
  requireTitle: boolean;
  newsSourceId: string | null;
}

export interface BudgetUsageDTO {
  pagesFetched: number;
  llmCallsUsed: number;
  tokensUsed: number;
  zeroYieldBatches: number;
  elapsedSeconds: number;
}

export interface RunCountersDTO {
  totalNodes: number;
  queuedNodes: number;
  completedNodes: number;
  failedNodes: number;
  skippedNodes: number;
  articlesFound: number;
  articlesDelivered: number;
  articlesRejected: number;
}

export interface ExplorationMissionDTO {
  id: string;
  name: string | null;
  goalPrompt: string;
  seedUrls: string[];
  topicKeywords: string[];
  budgetGuardrails: BudgetGuardrailsDTO;
  deliveryPolicy: DeliveryPolicyDTO;
  isActive: boolean;
  lastRunId: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface CreateMissionRequest {
  name?: string;
  goalPrompt: string;
  seedUrls: string[];
  topicKeywords?: string[];
  budgetGuardrails?: Partial<BudgetGuardrailsDTO>;
  deliveryPolicy?: Partial<DeliveryPolicyDTO>;
}

export interface UpdateMissionRequest extends Partial<CreateMissionRequest> {
  isActive?: boolean;
}

export interface TriggerMissionRunRequest {
  mode: ExplorationRunMode;
  budgetGuardrails?: Partial<BudgetGuardrailsDTO>;
}

export interface ExplorationRunDTO {
  id: string;
  missionId: string | null;
  mode: ExplorationRunMode;
  status: ExplorationRunStatus;
  stopReason: string | null;
  goalPrompt: string | null;
  seedUrls: string[];
  budgetGuardrails: BudgetGuardrailsDTO;
  deliveryPolicy: DeliveryPolicyDTO;
  budgetUsage: BudgetUsageDTO;
  counters: RunCountersDTO;
  createdAt: string;
  updatedAt: string;
  startedAt: string | null;
  finishedAt: string | null;
}

export interface ExplorationRunDetailDTO extends ExplorationRunDTO {
  lastError: string | null;
}

export interface CreateAdHocRunRequest {
  mode: ExplorationRunMode;
  goalPrompt: string;
  seedUrls: string[];
  topicKeywords?: string[];
  budgetGuardrails?: Partial<BudgetGuardrailsDTO>;
  deliveryPolicy?: Partial<DeliveryPolicyDTO>;
}

export interface ExplorationStepDTO {
  id: string;
  runId: string;
  sequence: number;
  phase: ExplorationStepPhase;
  action: ExplorationStrategyAction | null;
  decisionSource: ExplorationDecisionSource;
  rationale: string;
  tokensUsed: number;
  latencyMs: number;
  createdAt: string;
}

export interface ExplorationNodeDTO {
  id: string;
  runId: string;
  parentId: string | null;
  kind: ExplorationNodeKind;
  status: ExplorationNodeStatus;
  url: string;
  title: string | null;
  depth: number;
  decisionSource: ExplorationDecisionSource;
  confidence: number | null;
  clusterLabel: string | null;
  isProblem: boolean;
  errorKind: string | null;
  httpStatus: number | null;
  deliveredItemId: string | null;
  qualityScore: number | null;
  discoveredAt: string;
}

export interface ExplorationBlueprintVersionDTO {
  version: number;
  status: ExplorationBlueprintStatus;
  diffSummary: string;
  reliabilityScore: number;
  articleLift: number | null;
  noiseReduction: number | null;
  createdAt: string;
  promotedAt: string | null;
}

export interface ExplorationBlueprintDTO {
  id: string;
  matchHost: string;
  name: string | null;
  status: ExplorationBlueprintStatus;
  reliabilityScore: number;
  activeVersion: number | null;
  latestVersion: number | null;
  candidateVersion: number | null;
  updatedAt: string;
  createdAt: string;
}

export interface ExplorationBlueprintDetailDTO extends ExplorationBlueprintDTO {
  versions: ExplorationBlueprintVersionDTO[];
}

export interface CreateBlueprintRequest {
  matchHost: string;
  name?: string;
}

export interface UpdateBlueprintRequest {
  name?: string;
}

export interface DeliverNodeResponse {
  nodeId: string;
  delivered: boolean;
  alreadyExists: boolean;
  itemId: string | null;
  qualityScore: number | null;
  rejectReasons: string[];
}

export interface RetryFailedRunResponse {
  retriedCount: number;
  run: ExplorationRunDTO;
}

export interface ListMissionsResponse {
  items: ExplorationMissionDTO[];
}

export interface ListRunsResponse {
  items: ExplorationRunDTO[];
  total: number;
}

export interface ListNodesResponse {
  items: ExplorationNodeDTO[];
  total: number;
}

export interface ListStepsResponse {
  items: ExplorationStepDTO[];
}

export interface ListBlueprintsResponse {
  items: ExplorationBlueprintDTO[];
}

/** Payload of the SSE `state` event. */
export interface RunStateEventPayload {
  runId: string;
  status: ExplorationRunStatus;
  stopReason: string | null;
  budgetUsage: BudgetUsageDTO;
  counters: RunCountersDTO;
  updatedAt: string;
}

/** Payload of the SSE `done` event. */
export interface RunDoneEventPayload {
  runId: string;
  status: ExplorationRunStatus;
  stopReason: string | null;
  finishedAt: string;
}

/**
 * Guardrail presets shown as cards in the launcher. Page caps follow the
 * product decision: light probe 10 / standard 40 / deep 120.
 */
export const BUDGET_PRESETS: Record<ExplorationBudgetPreset, BudgetGuardrailsDTO> = {
  [ExplorationBudgetPreset.Light]: {
    maxPages: 10,
    maxDepth: 2,
    maxLlmCalls: 6,
    maxTokens: 16000,
    maxZeroYieldBatches: 2,
    maxConcurrency: 2,
    timeBudgetSeconds: 120,
    domainScope: ExplorationDomainScope.RegistrableDomain,
    robotsPolicy: ExplorationRobotsPolicy.Respect,
    freshnessWindowHours: 72,
  },
  [ExplorationBudgetPreset.Standard]: {
    maxPages: 40,
    maxDepth: 3,
    maxLlmCalls: 12,
    maxTokens: 40000,
    maxZeroYieldBatches: 3,
    maxConcurrency: 3,
    timeBudgetSeconds: 300,
    domainScope: ExplorationDomainScope.RegistrableDomain,
    robotsPolicy: ExplorationRobotsPolicy.Respect,
    freshnessWindowHours: 72,
  },
  [ExplorationBudgetPreset.Deep]: {
    maxPages: 120,
    maxDepth: 4,
    maxLlmCalls: 40,
    maxTokens: 160000,
    maxZeroYieldBatches: 4,
    maxConcurrency: 4,
    timeBudgetSeconds: 900,
    domainScope: ExplorationDomainScope.RegistrableDomain,
    robotsPolicy: ExplorationRobotsPolicy.Respect,
    freshnessWindowHours: 168,
  },
};

/** Default delivery policy; `autoIngestToItems` must default to true. */
export const DEFAULT_DELIVERY_POLICY: DeliveryPolicyDTO = {
  autoIngestToItems: true,
  minArticleQualityScore: 0.55,
  minContentChars: 200,
  requireTitle: true,
  newsSourceId: null,
};

/** Run statuses considered "in flight" for the KPI strip active count. */
export const ACTIVE_RUN_STATUSES: ReadonlySet<ExplorationRunStatus> = new Set([
  ExplorationRunStatus.Pending,
  ExplorationRunStatus.Planning,
  ExplorationRunStatus.Exploring,
  ExplorationRunStatus.Reflecting,
  ExplorationRunStatus.Paused,
]);

/** Terminal run statuses; a run in one of these no longer streams. */
export const TERMINAL_RUN_STATUSES: ReadonlySet<ExplorationRunStatus> = new Set([
  ExplorationRunStatus.Completed,
  ExplorationRunStatus.Failed,
  ExplorationRunStatus.Canceled,
  ExplorationRunStatus.BudgetExhausted,
]);
