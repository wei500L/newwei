# EXPLORE-ENGINE-001 · 统一状态机探索引擎（Observe → Plan → Act → Reflect）

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-ENGINE-001.prompt.md)

## 任务记录

- 状态：`merged`；[#194](https://github.com/wei500L/newwei/pull/194) → merge `6a9eea553eeaafd21f1bd3f39573b26986a64f2d`（2026-12-01）；最终分支 head `7d4ee85367dc` 普通 CI [46721018352](https://github.com/wei500L/newwei/actions/runs/46721018352) 4 主 job 全 success（2 regen skipped 不算通过）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 2B（与 `EXPLORE-PLANNER-001`、`EXPLORE-DELIVERY-001`、`EXPLORE-QUEUE-001` 4 路并行，零文件冲突）。
- 前置：`EXPLORE-CORE-001`、`EXPLORE-PREFILTER-001`（均已合入 `origin/main`，见 #190/#189）。
- 分支：`codex/explore-engine`；worktree：`/Users/oo/project/newwei-explore-engine`。
- 独占范围：`apps/api-go/internal/exploration/engine/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-engine`；[PR #194](https://github.com/wei500L/newwei/pull/194)（Ready，非 draft）；worktree `/Users/oo/project/newwei-explore-engine`。
- 最终 head SHA（代码）：`86a180f26315f25e4187396de57d586f87bb12ad`（其后本交付记录为纯文档提交）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run `46718437531`，`conclusion=success`，`headSha=86a180f26315f25e4187396de57d586f87bb12ad`；`verify`、`globe-vendor`、`api-go-user-settings-integration`、`vector-integration` 均 success；`contract-baseline-regen`、`go-modules-regen` 为 skipped（不计通过）。
- 实际范围：
  - 新增 `apps/api-go/internal/exploration/engine/fetcher.go`：`UnifiedFetcher` 实现 `domain.Fetcher`，依赖小接口注入 `crawl4ai.CrawlPipeline` 与 `crawlmetadata.Discovery`（Sitemap/RSS 快通道）；`DiscoverSeeds` 按 `EntryStrategy.SeedMode` 发现并以 `status == degraded` 强制回退 `auto`，合并用户 `SeedURLs` 后经 `extract.CanonicalizeURL`/`extract.CheckScope` 去重过滤；`FetchPage` 组装干净 `crawl4ai.PipelineRequest`（不含任何 `extraction_strategy`/`llm_config`），遵守 `RobotsPolicy`（`HTTPRobotsGate` 校验）与超时。
  - 新增 `guardrails.go`：`GuardrailEvaluator.CheckBeforeStep`（页数/LLM/Token/时间/连续零产出饱和）+ `CheckAfterBatch`（反爬挑战比例触发 `backoff_challenge` 延迟或中止）。
  - 新增 `runner.go`：`Runner` 统一状态机，`StartRun`/`ExecuteStep`/`ExecuteReflect` + `PauseRun`/`ResumeRun`/`CancelRun`/`RetryFailedNodes`；production、dry_run、replay 共用同一代码，dry_run 收窄预算且跳过真实入库/蓝图晋升；原子预算与计数账本、SSE 事件、集群规划扣减、蓝图漂移降级与晋升门控。
  - 新增 `engine_test.go`：全套 fake 依赖覆盖 dry_run/production 同引擎且 dry_run 不入库、autoIngest 递增 articlesDelivered、预算耗尽→budget_exhausted、连续零产出→saturated_zero_yield、paused/canceled 立即停手不再入队、degraded 蓝图自动回退 auto 发现。
- 排除项：未触碰 `apps/api-go/internal/crawlfrontier*`、`apps/api-go/cmd/api/*`、`apps/web/**` 与其他并行 Wave 2 包；无旧包 import；无 `map[string]any`/`[]any`/`interface{}` 承载业务数据；无合成 `CrawlTask`。
- 剩余问题：
  - 本机遵守禁令未运行 `go build`/`go test`/`go vet`/`pnpm test`/Docker/服务，运行证据以普通 CI 精确 head 为准；
  - 真实 crawl4ai / LiteLLM / itemsingest 未连接，需后续装配（Wave 2C/2D 与 API 接线）真实验证；
  - Wave 3 API/Queue 接线前，`RunnerStore` 为 `domain.Store` 的子集接口，需在实际 wiring 处注入 `*store.MySQLStore`。
