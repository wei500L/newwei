# 执行提示词 · EXPLORE-CORE-001 · V2 Prisma Schema、强类型领域契约与原子 MySQL 存储层

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-CORE-001.md`

- **波次**：Wave 1A（可与 `EXPLORE-PREFILTER-001` 完全并行）
- **前置**：无
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-core -b codex/explore-core origin/main`

## 目标

为新一代 AI 自主探索系统（Exploration Engine V2）建立强类型 Prisma 数据模型、Go 领域模型与接口契约（`internal/exploration/domain`），以及原子化、带 `orgId` 隔离的 MySQL 存储层（`internal/exploration/store`），作为 Wave 2 四个并行包的稳定编译地基。

彻底消除旧系统的 4 个底层病灶：
1. `crawlfrontierllm.Object` / `jsvalue` 动态无类型 JSON 拼接 → 100% 具名强类型 Go Struct；
2. 每次节点完成全量查询该 Run 所有节点重算统计（`crawlfrontierllm/refresh.go:20-227`） → MySQL 原子增量计数 + 行锁预算扣减；
3. `AppendEvent` 用 `SELECT COUNT(*)` 无事务算序号并发撞车（`crawlfrontierllm/workflow.go:39-67`） → 事务锁行取 `COALESCE(MAX(sequence), 0) + 1`；
4. 挂靠合成 `CrawlTask` 壳（`crawlfrontierllm/learn.go:798-833`） → `ExplorationRun` 独立建表，不依赖合成 `CrawlTask`。

## 允许修改/新增的文件（严格边界）

1. `packages/db/prisma/schema.prisma`：仅追加下方 6 张表和 6 个枚举；**不得修改或删除现有任何 `CrawlFrontier*` / `CrawlSiteProfile*` / `CrawlStrategyWorkflow*` 模型**。
2. `packages/db/prisma/migrations/20261129000000_add_exploration_v2/migration.sql`：对应完整 MySQL 8 DDL（字符集与外键/索引风格与现有迁移目录一致；先查看 `packages/db/prisma/migrations/` 最近两个迁移文件对齐风格）。
3. `apps/api-go/internal/exploration/domain/`（全量新建）：
   - `types.go`：实体模型、状态枚举、预算/计数结构
   - `config.go`：`BudgetGuardrails`、`DeliveryPolicy`、`BlueprintConfig` 及 `Normalize()` / `Validate()`
   - `contracts.go`：Wave 2 必须实现的全部 Go 接口及请求/响应强类型 Struct
   - `errors.go`：带 HTTP 状态码的 `DomainError` 与哨兵错误
   - `config_test.go`：默认值、范围 clamp、非法值拒绝、自动入库默认 `true` 等单测
4. `apps/api-go/internal/exploration/store/`（全量新建）：
   - `store.go`：`MySQLStore` 构造、`withTx` 辅助、时间/JSON 编解码 helper
   - `mission_store.go`：Mission CRUD（全部带 `orgId` 过滤）
   - `blueprint_store.go`：Blueprint CRUD、`MatchBlueprintForHost`、创建候选版本 `CreateBlueprintVersion`、单事务批准晋升 `ApproveBlueprintVersion`、回滚 `RollbackBlueprintVersion`、漂移状态更新 `RecordBlueprintOutcome`
   - `run_store.go`：Run 创建/查询、CAS 状态转移 `TransitionRunStatus`、原子增量计数 `IncrementRunCounters`、行锁预算扣减 `ConsumeBudget`
   - `node_store.go`：批量幂等写入 `UpsertNodes`（`INSERT IGNORE` / `ON DUPLICATE KEY` 基于 `UNIQUE(runId, urlFingerprint)`）、按优先级认领 `ClaimQueuedNodes`、状态与产出更新 `UpdateNodeOutcome`、分页筛选 `ListNodes`、失败节点重试重置 `RequeueFailedNodes`
   - `step_store.go`：事务安全 `AppendStep` 与时间线查询 `ListSteps`
   - `store_test.go`：使用 fake DB / sqlmock 覆盖 `orgId` 租户隔离、CAS 状态冲突、预算耗尽边界、蓝图晋升与回滚事务语义

**禁止触碰**：`apps/api-go/internal/crawl*`、`apps/api-go/cmd/api/*`、`apps/api-go/internal/httproute/*`、`apps/web/**`。

## 详细规格

### 1. Prisma 枚举与模型
- 枚举：
  - `ExplorationRunStatus`: `pending`, `planning`, `exploring`, `reflecting`, `paused`, `completed`, `failed`, `canceled`, `budget_exhausted`
  - `ExplorationRunMode`: `production`, `dry_run`, `replay`
  - `ExplorationNodeKind`: `seed`, `hub`, `list`, `article`, `feed`, `unknown`
  - `ExplorationNodeStatus`: `queued`, `fetching`, `completed`, `skipped`, `failed`, `canceled`
  - `ExplorationBlueprintStatus`: `draft`, `candidate`, `active`, `degraded`, `archived`
  - `ExplorationStepPhase`: `observe`, `plan`, `act`, `reflect`, `deliver`, `guardrail`
- 6 张模型（所有关联 `Org` 外键 `onDelete: Cascade`，字段与索引以 `EXPLORATION-V2-ARCHITECTURE.md` 为准）：
  - `ExplorationBlueprint`：`id`, `orgId`, `name`, `description?`, `matchHost`, `status`, `activeVersion`, `config (Json)`, `reliabilityScore (Float @default(0.5))`, `consecutiveFailures (Int @default(0))`, `lastVerifiedAt?`, `createdById`, `updatedById?`, `createdAt`, `updatedAt`；`@@unique([orgId, name])`, `@@index([orgId, matchHost, status])`
  - `ExplorationBlueprintVersion`：`id`, `blueprintId`, `orgId`, `version`, `status`, `sourceRunId?`, `rationale? (@db.Text)`, `evidenceMetrics (Json?)`, `config (Json)`, `diffSummary (Json?)`, `createdById`, `approvedById?`, `approvedAt?`, `createdAt`；`@@unique([blueprintId, version])`, `@@index([orgId, blueprintId, status])`
  - `ExplorationMission`：`id`, `orgId`, `name`, `description?`, `goalPrompt (@db.Text)`, `seedUrls (Json)`, `topicKeywords (Json)`, `blueprintId?`, `newsSourceId?`, `guardrails (Json)`, `deliveryPolicy (Json)`, `isActive (Boolean @default(true))`, `createdById`, `updatedById?`, `createdAt`, `updatedAt`；`@@unique([orgId, name])`, `@@index([orgId, isActive, updatedAt])`
  - `ExplorationRun`：`id`, `orgId`, `missionId?`, `blueprintId?`, `blueprintVersion?`, `mode`, `status`, `goalPrompt (@db.Text)`, `seedUrls (Json)`, `topicKeywords (Json)`, `guardrails (Json)`, `deliveryPolicy (Json)`, `budgetUsage (Json)`, `counters (Json)`, `pagesFetched (Int @default(0))`, `articlesFound (Int @default(0))`, `articlesDelivered (Int @default(0))`, `llmCallsUsed (Int @default(0))`, `tokensUsed (Int @default(0))`, `failedNodes (Int @default(0))`, `stopReason?`, `lastError? (@db.Text)`, `startedAt?`, `finishedAt?`, `createdById`, `createdAt`, `updatedAt`；`@@index([orgId, status, createdAt])`, `@@index([orgId, missionId, createdAt])`
  - `ExplorationNode`：`id`, `runId`, `orgId`, `parentNodeId?`, `url (@db.Text)`, `canonicalUrl? (@db.Text)`, `urlFingerprint (@db.VarChar(64))`, `kind`, `status`, `depth (Int @default(0))`, `clusterKey?`, `title?`, `priorityScore (Float @default(0))`, `freshnessScore (Float @default(0))`, `qualityScore? (Float)`, `decisionAction?`, `decisionSource?`, `decisionReason? (@db.Text)`, `decisionConfidence? (Float)`, `crawlResultId?`, `deliveredItemId?`, `httpStatus? (Int)`, `contentSnippet? (@db.Text)`, `lastError? (@db.Text)`, `discoveredAt`, `fetchedAt?`, `createdAt`, `updatedAt`；`@@unique([runId, urlFingerprint])`, `@@index([runId, status, priorityScore])`, `@@index([orgId, runId, kind])`
  - `ExplorationStep`：`id`, `runId`, `orgId`, `sequence (Int)`, `phase`, `nodeId?`, `title`, `summary (@db.Text)`, `decisionPayload (Json?)`, `metrics (Json?)`, `durationMs (Int @default(0))`, `error? (@db.Text)`, `createdAt`；`@@unique([runId, sequence])`, `@@index([runId, phase, sequence])`
- 同步在 `model Org` 中追加 6 个反向关系字段（仅追加，不改其他字段）。

### 2. Go 强类型默认值与约束（`domain/config.go`）
- `DefaultBudgetGuardrails()`：`MaxPages: 40` (1..500), `MaxDepth: 3` (1..6), `MaxLLMCalls: 12` (0..50), `MaxTokens: 40000` (0..200000), `MaxZeroYieldBatches: 3` (1..10), `MaxConcurrency: 3` (1..8), `TimeBudgetSeconds: 300` (10..1800), `DomainScope: DomainScopeRegistrableDomain`, `RobotsPolicy: RobotsPolicyRespect`, `FreshnessWindowHours: 72` (1..720).
- `DefaultDeliveryPolicy()`：**`AutoIngestToItems: true`**（用户已确认默认自动直通 `itemsingest`）, `MinArticleQualityScore: 0.55` (0..1), `MinContentChars: 200` (50..50000), `RequireTitle: true`.
- `BlueprintConfig`：包含 `EntryStrategy`、`Scope`、`Structure`、`Fetch`、`AutoPromote` 五个具名子结构体；`Validate()` 必须拒绝任何空 `matchHost`、非法枚举或越界超时。

### 3. `domain/contracts.go` 锁定接口
确保导出以下接口，供 Wave 2 四个包零冲突实现：
- `Store`（Mission / Blueprint / Run / Node / Step 全部方法）
- `Fetcher`（`DiscoverSeeds`, `FetchPage`）
- `Planner`（`PlanStep`）
- `MemoryLearner`（`ProposeBlueprintPatch`, `EvaluateDrift`）
- `DeliveryBridge`（`DeliverArticle`, `DeliverNodeByID`）
- `QueueProducer`（`EnqueueRunTick`, `EnqueueReflect`）
- `EventPublisher`（`PublishRunEvent`）

## 交付检查
- 全目录零 `map[string]any` / `interface{}` 业务字段，零 `crawlfrontier*` import。
- `gofmt -w` 格式化所有新建 `.go` 文件；完成静态自查后提交中文信息并推 Ready PR，填写 `tasks/EXPLORE-CORE-001.md` 交付记录。
