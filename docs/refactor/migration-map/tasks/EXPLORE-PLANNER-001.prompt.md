# 执行提示词 · EXPLORE-PLANNER-001 · 上下文感知 AI 探索规划官、租户熔断与证据门控蓝图记忆

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-PLANNER-001.md`
- `apps/api-go/internal/exploration/domain/contracts.go`（Wave 1 已合入）
- `apps/api-go/internal/litellmcompat/client.go`

- **波次**：Wave 2A（与 `EXPLORE-ENGINE-001`、`EXPLORE-DELIVERY-001`、`EXPLORE-QUEUE-001` 并行）
- **前置**：`EXPLORE-CORE-001` 与 `EXPLORE-PREFILTER-001` 必须已合入 `origin/main` 且 CI 绿灯
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-planner -b codex/explore-planner origin/main`

## 目标

新建 `apps/api-go/internal/exploration/planner`，实现 `domain.Planner` 与 `domain.MemoryLearner` 两个核心智能接口，彻底取代旧版 `crawlfrontierllm/{llm.go,llm_judge.go,llm_learn.go,llm_schema.go}`：
1. **复用共享网关**：100% 复用 `internal/litellmcompat.Client`（`Completion` / `Rerank`），严禁自写 HTTP 调用 LiteLLM；
2. **租户隔离熔断**：按 `(orgID, purpose)` 分桶熔断，消灭旧版全局进程内熔断误伤全平台的事故（`crawlfrontierllm/llm.go:126-155`）；
3. **上下文感知簇级规划**：输入 `extract.PageStructuralDigest`（压缩后的链接簇 + 正文密度 + 反爬信号）+ 任务目标 + 剩余预算，输出策略动作与簇级/候选级决策；
4. **证据门控站点记忆 + 改版漂移检测**：取代低效且昂贵的 3× Shadow Run，基于真实正文质量分/交付率/错误率决定蓝图晋升，并在站点改版导致连续低产出/高错时自动触发降级回退。

## 允许修改/新增的文件（严格边界）

仅新增 `apps/api-go/internal/exploration/planner/**`：
- `circuit.go`：`TenantCircuitBreaker`（按 `(orgID, purpose)` 隔离，默认连续 3 次失败熔断 2 分钟，支持 `Now` 注入与自动半开恢复）
- `prompts.go`：`BuildPlanMessages` / `BuildReflectMessages`（支持中英双语任务目标与站点摘要，紧凑 JSON 输入控制 Token 开销）
- `schema.go`：`PlanResponseFormat()`、`ReflectResponseFormat()`（严格 JSON Schema）与强类型解析校验函数 `ParsePlanDecision`、`ParseBlueprintPatchProposal`（白名单过滤，严禁任何 JS 代码、auth header 或 Crawl4AI LLM 提取配置进入蓝图补丁！）
- `planner.go`：`AIPlanner`（实现 `domain.Planner`）：
  - 定义小接口 `CompletionClient`（由 `*litellmcompat.Client` 直接满足）方便单测注入；
  - 入口检查：剩余 LLM 次数/Token 预算不足、模型未配置、或本租户 `plan` 熔断打开时，确定性降级到 `fallbackPlanFromDigest`（基于 `extract` 的簇级启发式得分与新鲜度选出优先抓取文章与扩展栏目，`DecisionSource = "heuristic_fallback"`）；
  - 正常路径：调用 `Completion`（`Metadata` 透传 `orgId`、`feature: "exploration_planner"`、`runId`、`nodeId` 供 `llmlogs` 记录）；解析失败计入本租户熔断并优雅降级；
  - 返回 `domain.PlanDecision`（含 `StrategyAction`：`continue` | `focus_articles` | `expand_hubs` | `backoff_challenge` | `stop_saturated`，各 `ClusterDecision`，置信度 clamp 在 `[0,1]`，`TokensUsed`，`Model`，`LatencyMs`）。
- `learner.go`：`BlueprintLearner`（实现 `domain.MemoryLearner`）：
  - `ProposeBlueprintPatch(ctx, req domain.ReflectRequest) (*domain.BlueprintPatchProposal, error)`：基于 Run 的真实证据（达标交付文章 URL/质量分样本、被拒绝/失败节点、各簇命中率）调用 LLM 产出带 `Rationale` 与 `DiffSummary` 的候选配置补丁；
  - `EvaluatePromotionGate(evidence domain.RunEvidence, policy domain.AutoPromotePolicy) domain.PromotionVerdict`：仅当 `policy.Enabled == true` 且 `ArticlesDelivered >= MinArticlesDelivered`、`AvgQualityScore >= MinQualityScore`、`ErrorRate <= MaxErrorRate`、`ChallengeRate <= 0.2` 时才允许自动晋升为 `active`，否则标记为 `candidate` 等待人工审核；
  - `EvaluateDrift(blueprint domain.ExplorationBlueprint, evidence domain.RunEvidence) domain.DriftVerdict`：若当前 `active` 蓝图运行后 `ErrorRate > 0.5` 或 `ChallengeRate > 0.4` 或（`PagesFetched >= 5 && ArticlesDelivered == 0`），连续 2 次即判定 `Drifted = true`，通知引擎将蓝图标记 `degraded` 并在下次自动回退 `auto` 探索重新学习。
- `planner_test.go`：覆盖正常 AI 规划、JSON 损坏降级、租户 A 熔断不影响租户 B、预算耗尽跳过 LLM、安全校验拒绝非法 Crawl4AI LLM 补丁、证据门控拒绝低质自动晋升、连续 2 次零产出触发蓝图漂移降级。

**禁止触碰**：`apps/api-go/internal/litellmcompat/*`、`apps/api-go/internal/crawlfrontier*`。

## 交付检查
- 确认 `grep -rn 'http\.Client\|crawlfrontier' apps/api-go/internal/exploration/planner/` 为空。
- `gofmt -w` 格式化并推 Ready PR，记录普通 CI 精确 `headSha` 并更新 `tasks/EXPLORE-PLANNER-001.md`。
