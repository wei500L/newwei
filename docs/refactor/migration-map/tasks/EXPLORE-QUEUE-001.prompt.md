# 执行提示词 · EXPLORE-QUEUE-001 · 高并发 BullMQ Worker、Redis 优先前沿与实时事件推流

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-QUEUE-001.md`
- `apps/api-go/internal/exploration/domain/{types.go,contracts.go}`
- `apps/api-go/internal/bullmq/{queue.go,worker.go,options.go,job.go}`

- **波次**：Wave 2D（与 `EXPLORE-PLANNER-001`、`EXPLORE-ENGINE-001`、`EXPLORE-DELIVERY-001` 并行）
- **前置**：`EXPLORE-CORE-001` 必须已合入 `origin/main` 且 CI 绿灯
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-queue -b codex/explore-queue origin/main`

## 目标

新建 `apps/api-go/internal/exploration/queue`，彻底打破旧版 `crawlfrontierllm/worker.go:49-55` 单线程 `Concurrency: 1` + `1/1000ms` 吞吐瓶颈，基于共享 `internal/bullmq` 提供：
1. 可配置高并发的 `exploration-step` 与 `exploration-reflect` 队列生产者与消费者；
2. 基于 Redis ZSET 的优先级前沿队列与同域礼貌访问冷却器；
3. 基于 Redis Pub/Sub（`exploration:events:v1`）的实时探索进度广播器（供 Wave 3A SSE 接口直连前端）。

## 允许修改/新增的文件（严格边界）

仅新增 `apps/api-go/internal/exploration/queue/**`：
- `protocol.go`：
  - 队列与频道常量：`QueueStep = "exploration-step"`、`QueueReflect = "exploration-reflect"`、`JobNameStep = "exploration-run-tick"`、`JobNameReflect = "exploration-run-reflect"`、`EventChannel = "exploration:events:v1"`；
  - 强类型 `StepJobData` / `ReflectJobData`（必须包含 `orgId`、`runId`、`traceId` JSON 字段，确保兼容 `bullmq.OrgIDFromData`）。
- `producer.go`：`Producer` 实现 `domain.QueueProducer`：
  - 内部复用 `bullmq.NewQueue(client, "bull", QueueStep)` 与 `QueueReflect`；
  - `EnqueueRunTick` 使用 `bullmq.Deduplication{ID: "exploration-tick:" + job.RunID}`，支持可选 `Delay`（反爬退避）；
  - `EnqueueReflect` 使用 `bullmq.Deduplication{ID: "exploration-reflect:" + job.RunID}`；
  - 重试策略：`Attempts: 3`、`Backoff: &bullmq.Backoff{Type: "exponential", Delay: 3000}`。
- `frontier_scheduler.go`：`RedisFrontierScheduler`：
  - Key 全部含 `orgId` 隔离：`exploration:frontier:<orgId>:<runId>`（ZSET，TTL 24h）与 `exploration:host-cooldown:<orgId>:<host>`；
  - `PushCandidates(ctx, orgID, runID string, items []FrontierEntry) error`：按 `priorityScore*0.7 + freshnessScore*0.3` 批量写入 ZSET；
  - `PopTop(ctx, orgID, runID string, limit int) ([]string, error)`：使用原子 `ZPOPMAX` 防止并发 worker 抢占同一节点；
  - `AcquireHostCooldown(ctx, orgID, host string, minGap time.Duration) (bool, error)`：基于 `SET NX PX` 实现同站点访问礼貌限速；
  - `ClearRun(ctx, orgID, runID string) error`。
- `worker.go`：`Runtime` 管理两个 `bullmq.Worker`（`stepWorker` 默认并发 `4`，clamp `1..16`；`reflectWorker` 默认并发 `2`，clamp `1..8`）：
  - 通过小接口 `StepExecutor`（`ExecuteStep(ctx, orgID, runID)` / `ExecuteReflect(ctx, orgID, runID)`）解耦 `engine`；
  - `FailurePolicy`：`errors.As(err, &unrecoverable)` 或 `domain.IsPermanentError(err)` 返回 `{Final: true, Permanent: true}` 不重试，其他遵循 `job.FinalFailure()`；
  - 独立 blocking Redis client 生命周期管理（`Start(ctx)` / `Close(ctx)` 优雅排空）。
- `events.go`：`RedisEventPublisher` 实现 `domain.EventPublisher` + `SubscribeRunEvents(ctx, client, orgID, runID) (<-chan domain.RunRealtimeEvent, func(), error)` 供 Wave 3A SSE Handler 直接复用（按 `orgId` + `runId` 严格过滤，非匹配租户事件绝不泄漏）。
- `queue_test.go`：覆盖 Job JSON 含 `orgId`、去重 ID 生成、永久错误不重试策略、ZSET 优先级弹出与 host 冷却逻辑、事件过滤租户隔离。

**禁止触碰**：`apps/api-go/internal/bullmq/*`、`apps/api-go/internal/crawlqueue/*`、`apps/api-go/cmd/api/*`。

## 交付检查
- 严格复用 `internal/bullmq`，严禁拷贝 Lua 脚本或自建阻塞轮询。
- `gofmt -w` 格式化并推 Ready PR，记录普通 CI 精确 `headSha` 并更新 `tasks/EXPLORE-QUEUE-001.md`。
