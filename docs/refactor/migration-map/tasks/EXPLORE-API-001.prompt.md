# 执行提示词 · EXPLORE-API-001 · Exploration V2 REST + SSE API、网关接线与合约对齐

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`（**重点阅读第三节锁定 API 与 SSE 契约**）
- `docs/refactor/migration-map/tasks/EXPLORE-API-001.md`
- `apps/api-go/internal/httproute/{all_routes.go,contract_registration_test.go}`
- `apps/api-go/cmd/api/main.go`

- **波次**：Wave 3A（与前端 `EXPLORE-WEB-001` 严格按锁定契约并行，零文件冲突）
- **前置**：Wave 2 全部 4 项（`PLANNER`、`ENGINE`、`DELIVERY`、`QUEUE`）必须已合入 `origin/main` 且 CI 绿灯
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-api -b codex/explore-api origin/main`

## 目标

装配 Wave 1–2 的全部组件，提供完整的 `/api/admin/exploration/*` REST + SSE 生产接口与 BullMQ Worker 接线，同时保持所有旧路由和 `httproute/contract_registration_test.go` 100% 通过（旧模块留待 Wave 4 退役）。

## 允许修改/新增的文件（严格边界）

1. 新增 `apps/api-go/internal/exploration/api/**`：
   - `dto.go`：严格对齐 `EXPLORATION-V2-ARCHITECTURE.md` 第三节的全部 Request/Response 强类型 DTO、校验与 `domain` 转换函数（时间输出 RFC3339 毫秒 UTC；`deliveryPolicy.autoIngestToItems` 缺省默认 `true`）；
   - `handler.go`：实现 23 条 REST 路由（`missions` CRUD + `run`、`runs` CRUD + `nodes`/`steps`/`pause`/`resume`/`cancel`/`retry-failed`、`nodes/:id/deliver`、`blueprints` CRUD + `versions/:version/{approve,rollback}`）；
     - 鉴权复用 `authhttp.Authenticator`（`crawl.read` / `crawl.write`，其中 `POST /nodes/:id/deliver` 需同时具备 `crawl.write` + `items.write`）；
     - 所有读写严格传入 `identity.OrgID`，跨租户与不存在均返回 `404`；
     - 响应统一走 `httpx.WriteJSON` / `authhttp.Write*`。
   - `sse.go`：`GET /api/admin/exploration/runs/:id/stream`：
     - 鉴权并校验 Run 归属 `identity.OrgID`；
     - 设置 `Content-Type: text/event-stream`、`Cache-Control: no-cache`、`Connection: keep-alive`、`X-Accel-Buffering: no`；
     - 订阅 `queue.SubscribeRunEvents(ctx, redisClient, identity.OrgID, runID)`，按 `event: step` / `state` / `done` 推送，每 20s 发送 `: heartbeat\n\n`，客户端断连或 Run 终态即关闭订阅；
   - `handler_test.go`：覆盖权限校验（401/403）、跨租户 404、参数校验 400、全部 23 条路由成功路径与错误映射。
2. 新增 `apps/api-go/internal/httproute/exploration_routes.go` + `exploration_routes_test.go`（定义 `ExplorationKey = "/api/admin/exploration"` 与 `WithExploration(rules []Rule) []Rule`），在 `apps/api-go/internal/httproute/all_routes.go` 最小增量追加 `rules = WithExploration(rules)`。
3. 新增 `apps/api-go/cmd/api/exploration.go`：
   - `wireExplorationHTTP(...)`：装配 `store.NewMySQLStore`、`extract`、`planner.NewAIPlanner`（注入共享 `*litellmcompat.Client` + `llmlogs.CompletionWriter`）、`planner.NewBlueprintLearner`、`delivery.NewItemsIngestBridge`（注入共享 `*itemsingest.Service`）、`engine.NewUnifiedFetcher`（注入共享 `*crawl4ai.Client` + `*crawlmetadata.Discovery`）、`queue.NewProducer`、`queue.NewRedisEventPublisher`、`engine.NewRunner`，并挂载 `gateway.Handle(httproute.ExplorationKey, ...)`；
   - `wireExplorationWorker(...)`：受现有 `BULLMQ_WORKERS_ENABLED` 门控控制，构建并启动 `queue.Runtime`（`exploration-step` + `exploration-reflect`）；
   - 在 `apps/api-go/cmd/api/main.go` 仅做最小增量注册与优雅停机 `Close`，严禁删除或改动其他任何模块接线。
4. 同步更新 `apps/api-go/internal/apidocs/openapi.snapshot.json` 与 `apps/api-go/contracts/auth-matrix.json`：追加全部 23 条 `/api/admin/exploration/*` 路由及其权限，确保 `internal/httproute/contract_registration_test.go` 全绿（不删旧路由）。
5. `apps/api-go/internal/newssourcescheduler/` 最小增量：若新闻源元数据/配置包含 `explorationMissionId`（非空），允许通过 `delivery.BuildStartRunRequest` 调用注入的可选 `ExplorationStarter` 发起 V2 Run；未配置时完全保持原有调度行为。

**禁止触碰**：`apps/web/**`、`apps/api-go/internal/crawlfrontier*`（留待 Wave 4 统一清理）。

## 交付检查
- **对齐已合入前端契约**：先核对已合入 `main` 的 `apps/web/app/(app)/admin/ops/exploration/{exploration.types.ts,exploration-api.ts,use-run-stream.ts}`，确保 `dto.go` 与 `sse.go` 的全部字段名、路径、查询参数与 SSE 事件载荷（`step` / `state` / `done`）与前端 100% 逐字段匹配。
- **Worker 适配提示**：`engine.Runner.ExecuteStep` 返回 `(domain.StepTickResult, error)` 而 `queue.StepExecutor.ExecuteStep` 返回 `error`，在 `cmd/api/exploration.go` 用一个 4 行轻量适配器转发即可，无需改动 `engine` 或 `queue` 包。
- 静态检查 `main.go` 启动与优雅关闭链路、权限矩阵和 OpenAPI 路径集合完全匹配。
- `gofmt -w` 格式化并推 Ready PR，记录普通 CI 精确 `headSha` 并更新 `tasks/EXPLORE-API-001.md`。
