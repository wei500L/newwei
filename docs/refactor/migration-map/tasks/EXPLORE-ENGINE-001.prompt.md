# 执行提示词 · EXPLORE-ENGINE-001 · 统一状态机探索引擎（Observe → Plan → Act → Reflect）

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-ENGINE-001.md`
- `apps/api-go/internal/exploration/domain/{types.go,config.go,contracts.go}`
- `apps/api-go/internal/exploration/extract/digest.go`
- `apps/api-go/internal/crawl4ai/pipeline_client.go`
- `apps/api-go/internal/crawlmetadata/sitemap_discovery.go`

- **波次**：Wave 2B（与 `EXPLORE-PLANNER-001`、`EXPLORE-DELIVERY-001`、`EXPLORE-QUEUE-001` 并行）
- **前置**：`EXPLORE-CORE-001` 与 `EXPLORE-PREFILTER-001` 必须已合入 `origin/main` 且 CI 绿灯
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-engine -b codex/explore-engine origin/main`

## 目标

新建 `apps/api-go/internal/exploration/engine`，用**单一状态机引擎**彻底取代旧系统割裂的双轨实现（`crawlstrategyruns/runtime.go` 同步试运行 vs `crawlfrontiernode/{service.go,execute.go,native_execute.go,discover.go}` 生产运行）：
1. `production`、`dry_run`、`replay` 三种模式共用同一套 `Observe → Plan → Act → Reflect → Deliver` 状态机；
2. 彻底废除合成 `CrawlTask` 壳（`ExplorationRun` 直接推进）；
3. 内置预算账本护栏（页数/深度/LLM 次数/Token/时间/连续零产出饱和早停/反爬熔断降速）；
4. 集成站点蓝图漂移检测：若当前 `active` 蓝图触发 `degraded`，自动忽略过期 URL/DOM 约束，回退 `auto` 全量探索重新学习。

## 允许修改/新增的文件（严格边界）

仅新增 `apps/api-go/internal/exploration/engine/**`：
- `fetcher.go`：`UnifiedFetcher` 实现 `domain.Fetcher`：
  - 依赖小接口注入 `crawl4ai` 抓取能力（`*crawl4ai.Client.CrawlPipeline`）与 `crawlmetadata.Discovery`（`DiscoverSitemapCandidatesForSeed` / `DiscoverRSSCandidates`）；
  - `DiscoverSeeds(ctx, req domain.SeedFetchRequest)`：根据 `Blueprint.EntryStrategy.SeedMode`（当蓝图 `status == degraded` 时强制回退 `auto`）先走 Sitemap/RSS 快通道获取新鲜文章种子，并合并用户输入 `SeedURLs`，全部经 `extract.CanonicalizeURL` + `extract.CheckScope` 去重过滤；
  - `FetchPage(ctx, req domain.PageFetchRequest)`：组装干净的 `crawl4ai.PipelineRequest`（**严格禁止传入任何 `extraction_strategy` / `llm_config` 参数**，严格遵守 `RobotsPolicy` 与超时）；将返回的 Markdown 与 `Links` 转换为 `domain.PageFetchResult`。
- `guardrails.go`：`GuardrailEvaluator`：
  - `CheckBeforeStep(run *domain.ExplorationRun, now time.Time) (stop bool, stopReason string)`：检查 `MaxPages`、`TimeBudgetSeconds`、`MaxZeroYieldBatches`；
  - `CheckAfterBatch(batchStats BatchStats, guardrails domain.BudgetGuardrails) (stop bool, stopReason string, delay time.Duration)`：检测反爬挑战页比例过高（连续挑战页触发 `backoff_challenge` 延迟或中止，避免烧代理/浏览器）。
- `runner.go`：`Runner` 核心状态机编排器：
  - `NewRunner(opts RunnerOptions) *Runner`（注入 `Store`、`Fetcher`、`Planner`、`MemoryLearner`、`DeliveryBridge`、`QueueProducer`、`EventPublisher`、`Now`）
  - `StartRun(ctx, req domain.StartRunRequest) (*domain.ExplorationRun, error)`：
    - 校验 `orgId`、`SeedURLs`（非空且全部合法 `http`/`https`）、归一化 `Guardrails` 与 `DeliveryPolicy`（保留 `AutoIngestToItems` 默认 `true`）；
    - 自动加载指定 `BlueprintID` 或按首个 Seed host 调用 `Store.MatchBlueprintForHost`；
    - 创建 `ExplorationRun(status=planning)` 与初始 Seed 节点；
    - 若 `mode == dry_run`：自动收窄安全试跑上限（`maxPages <= 10`, `maxLLMCalls <= 3`, `timeBudgetSeconds <= 60`），在循环内同步执行 `ExecuteStep` 直至终态并执行 `ExecuteReflect`（不写真实外部入库、不晋升蓝图，但完整落库 `ExplorationStep` 与 `ExplorationNode`）；
    - 若 `mode == production` / `replay`：调用 `QueueProducer.EnqueueRunTick` 异步启动。
  - `ExecuteStep(ctx, orgID, runID string) (domain.StepTickResult, error)`：单步幂等推进：
    1. 加载 Run（校验 `orgId`）；若状态为 `canceled`/`paused`/`completed`/`failed`/`budget_exhausted` 直接返回终态；
    2. 若处于 `planning`：执行 `DiscoverSeeds` → 批量 `Store.UpsertNodes` → `AppendStep(phase=observe)` → CAS 转移 `planning → exploring`；
    3. 检查 `GuardrailEvaluator.CheckBeforeStep`；若耗尽/饱和，CAS 转移 `exploring → reflecting` 并投递 `EnqueueReflect`；
    4. 认领一批最高优先级 `queued` 节点（受 `MaxConcurrency` 与剩余页数限制），用受控 goroutine 并发执行 `Fetcher.FetchPage` → `extract.BuildPageDigest`；
    5. 对每个抓取结果：
       - 若为挑战页/失败：标记节点 `failed`、记录 `httpStatus`/`lastError`；
       - 若为正文页（`LikelyPageKind == "article"` 或节点 `Kind == article`）：调用 `DeliveryBridge.DeliverArticle`（`dry_run` 仅评分不入库），回写 `qualityScore`/`deliveredItemId`，记录 `AppendStep(phase=deliver)`；
       - 若需继续扩展且 `depth < guardrails.MaxDepth` 且存在候选簇：调用 `Planner.PlanStep`（先原子扣减 LLM 预算），记录 `AppendStep(phase=plan)`，按 `PlanDecision` 批量 `UpsertNodes`（记录每节点的 `decisionAction`/`decisionSource`/`decisionReason`/`decisionConfidence`），并应用 `StrategyAction`（如 `stop_saturated` 立即进入 `reflecting`）；
    6. 原子调用 `Store.IncrementRunCounters` 与 `Store.ConsumeBudget`，发布 `EventPublisher.PublishRunEvent`；
    7. 若仍有 `queued` 节点且未触发停止条件，调用 `QueueProducer.EnqueueRunTick`（反爬降速时带 `Delay`）；否则 CAS 转移 `exploring → reflecting` 并投递 `EnqueueReflect`。
  - `ExecuteReflect(ctx, orgID, runID string) error`：
    - 校验 Run 处于 `reflecting`；收集本轮 `RunEvidence`；
    - 调用 `MemoryLearner.EvaluateDrift` 更新关联蓝图健康度（漂移时标记 `degraded`）；
    - 调用 `MemoryLearner.ProposeBlueprintPatch`；有有效补丁时在非 `dry_run` 模式下写入 `ExplorationBlueprintVersion(status=candidate)`，若通过 `EvaluatePromotionGate` 则自动晋升 `active`；
    - 记录 `AppendStep(phase=reflect)`，CAS 将 Run 置为终态（`completed` 或 `budget_exhausted`）并发布 `done` 事件。
  - 控制方法：`PauseRun`、`ResumeRun`、`CancelRun`、`RetryFailedNodes`（全部带 `orgId` 校验与 CAS 转移）。
- `engine_test.go`：用全套 fake 依赖覆盖：
  - `dry_run` 与 `production` 共用同一状态机，且 `dry_run` 绝不触发真实入库；
  - `autoIngestToItems=true` 时达标文章自动送入 `DeliveryBridge` 并递增 `articlesDelivered`；
  - 预算耗尽进入 `budget_exhausted` → `reflecting` → 终态；
  - 连续零产出触发 `saturated_zero_yield` 早停；
  - 遇到 `paused`/`canceled` 立即停手不再入队；
  - 蓝图 `degraded` 时自动回退 `auto` 发现模式。

**禁止触碰**：`apps/api-go/internal/crawlfrontier*`、`apps/api-go/cmd/api/*`。

## 交付检查
- 核对无任何合成 `CrawlTask` 创建、无旧 `crawlfrontier*` import、无 `map[string]any`。
- `gofmt -w` 格式化并推 Ready PR，记录普通 CI 精确 `headSha` 并更新 `tasks/EXPLORE-ENGINE-001.md`。
