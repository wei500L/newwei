# EXPLORE-QUEUE-001 · 高并发 BullMQ Worker、Redis 优先前沿与实时事件推流

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-QUEUE-001.prompt.md)

## 任务记录

- 状态：`merged`；[#192](https://github.com/wei500L/newwei/pull/192) → merge `d1087bd1a9c2b079e69f6242708bce40472e6a86`（2026-12-01）；最终分支 head `b6b648a2c133` 普通 CI [46719756141](https://github.com/wei500L/newwei/actions/runs/46719756141) 4 主 job 全 success（2 regen skipped 不算通过）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 2D（与 `EXPLORE-PLANNER-001`、`EXPLORE-ENGINE-001`、`EXPLORE-DELIVERY-001` 4 路并行，零文件冲突）。
- 前置：`EXPLORE-CORE-001`。
- 分支：`codex/explore-queue`；worktree：`/Users/oo/project/newwei-explore-queue`。
- 独占范围：`apps/api-go/internal/exploration/queue/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-queue`；[PR #192](https://github.com/wei500L/newwei/pull/192)（Ready，非 draft）；worktree `/Users/oo/project/newwei-explore-queue`（基于 `origin/main = 34ed0813` 创建）。
- 最终 head SHA（代码）：`201677608dfc6b2cd28a878c8d98d1691967fa72`（其后本交付记录为纯文档提交）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run `46717892295`，`conclusion=success`，`headSha=201677608dfc6b2cd28a878c8d98d1691967fa72`；`verify`、`vector-integration`、`api-go-user-settings-integration`、`globe-vendor` 均 success；`go-modules-regen`、`contract-baseline-regen` 为 skipped（不计通过）。
- 实际范围（仅新增 `apps/api-go/internal/exploration/queue/**`，共 6 个文件 1201 行）：
  - `protocol.go`：队列/作业/频道常量（`exploration-step`、`exploration-reflect`、`exploration-run-tick`、`exploration-run-reflect`、`exploration:events:v1`）；强类型 `StepJobData` / `ReflectJobData`（含 `orgId`/`runId`/`traceId`，兼容 `bullmq.OrgIDFromData`）；`FrontierEntry`。
  - `producer.go`：`Producer` 实现 `domain.QueueProducer`，复用 `bullmq.NewQueue`；step/reflect 去重 ID `exploration-tick:<runId>` / `exploration-reflect:<runId>`；`Attempts:3` + exponential `3000ms` 退避；`EnqueueRunTick` 支持可选 `Delay`（反爬退避）。
  - `frontier_scheduler.go`：`RedisFrontierScheduler`；ZSET `exploration:frontier:<orgId>:<runId>`（24h TTL，score=`priority*0.7+freshness*0.3`）；`ZPopMax` 原子弹出；`SET NX PX` 同域冷却 `exploration:host-cooldown:<orgId>:<host>`；`ClearRun`。
  - `worker.go`：`Runtime` 管理两个 `bullmq.Worker`（step 默认并发 4，clamp 1..16；reflect 默认 2，clamp 1..8）；`StepExecutor` 接口解耦 engine；`FailurePolicy`：`*bullmq.UnrecoverableError` 或 `domain.IsPermanentError` → `{Final:true,Permanent:true}` 不重试，其余遵循 `job.FinalFailure()`；独立 blocking Redis client 的 `Start`/`Close` 生命周期。
  - `events.go`：`RedisEventPublisher` 实现 `domain.EventPublisher`；`SubscribeRunEvents(ctx, client, orgID, runID)` 按 `(orgId, runId)` 严格过滤，空选择器不匹配，非本租户事件不泄漏。
  - `queue_test.go`：覆盖 Job JSON 含 `orgId`、去重 ID、永久错误不重试、ZSET 评分/原子弹出、host 冷却、事件租户过滤、并发 clamp、processor 解码/永久错误。
- 排除项：未触碰 `apps/api-go/internal/bullmq/*`、`apps/api-go/internal/crawlqueue/*`、`apps/api-go/cmd/api/*`；未引入任何旧 `crawlfrontier*` 包；未改 `apps/web`、共享地图（README/tasks/README/GAPS/BACKLOG）；未部署。
- 剩余问题：
  - 本机遵守禁令，未运行 `go build`/`go test`/`go vet`、Docker 或服务，未连接真实 Redis；运行证据以普通 CI 精确 head 为准。
  - Wave 2 并行零文件冲突；engine（`EXPLORE-ENGINE-001`）需实现 `queue.StepExecutor`（`ExecuteStep`/`ExecuteReflect`）；Wave 3A API 可复用 `queue.NewProducer`/`NewRuntime`/`NewRedisFrontierScheduler`/`SubscribeRunEvents`。
  - 真实 Redis Pub/Sub 订阅与 ZSET `PX` 冷却未在本地实连验证，仅由静态审查 + 单元测试覆盖其逻辑。
