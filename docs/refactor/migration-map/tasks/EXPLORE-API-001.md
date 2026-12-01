# EXPLORE-API-001 · Exploration V2 REST + SSE API、网关接线与合约对齐

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-API-001.prompt.md)

## 任务记录

- 状态：`merged`；[#196](https://github.com/wei500L/newwei/pull/196) → merge `85f14a28cc883f1f67559f2aebfc79bd96fa96cc`（2026-12-02）；最终分支 head `36ebe2044899` 普通 CI [46733905028](https://github.com/wei500L/newwei/actions/runs/46733905028) 4 主 job 全 success（2 regen skipped 不算通过）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 3A（与前端 `EXPLORE-WEB-001` 并行，零文件冲突）。
- 前置：Wave 2 全部 4 项（`EXPLORE-PLANNER-001`、`EXPLORE-ENGINE-001`、`EXPLORE-DELIVERY-001`、`EXPLORE-QUEUE-001`）。
- 分支：`codex/explore-api`；worktree：`/Users/oo/project/newwei-explore-api`。
- 独占范围：`apps/api-go/internal/exploration/api/**`、`apps/api-go/internal/httproute/{exploration_routes*.go,all_routes.go}`、`apps/api-go/cmd/api/{exploration.go,main.go}`、`apps/api-go/internal/newssourcescheduler/**`、`apps/api-go/internal/apidocs/openapi.snapshot.json`、`apps/api-go/contracts/auth-matrix.json`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-api` / [#196](https://github.com/wei500L/newwei/pull/196) / Ready（非 draft）
- 最终 head SHA：`f11e7fd482b7aae4d0bb935273bc558dd0de5f38`（本交付记录文档回填 commit 紧随该代码 head，二者同属 PR #196）
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run [46731727217](https://github.com/wei500L/newwei/actions/runs/46731727217) @ `f11e7fd4`，conclusion=`success`；`verify`、`api-go-user-settings-integration`、`vector-integration`、`globe-vendor` 均 success；`contract-baseline-regen` 与 `go-modules-regen` skipped（不计通过）。
- 实际范围 / 排除项：新增 `internal/exploration/api/**`（dto/handler/sse/handler_test，23 条 REST 路由 + SSE）；新增 `httproute/exploration_routes*.go` 并在 `all_routes.go` 最小增量追加 `WithExploration`；新增 `cmd/api/exploration.go`（`wireExplorationHTTP` + `wireExplorationWorker`，含 `StepTickResult→error` 适配器）并在 `main.go` 最小增量注册与 Close；更新 `openapi.snapshot.json` 与 `auth-matrix.json` 23 条路由；`newssourcescheduler` 最小增量支持 `explorationMissionId` 经可选 `ExplorationStarter` 发起 V2 Run。未触碰 `apps/web/**` 与 `internal/crawlfrontier*`。
- 剩余问题：按仓库纪律本机未运行 build/test，未连接真实 Crawl4AI/LiteLLM/MySQL/Redis/Mongo 做端到端验证；真实运行证据以普通 CI 精确 head 为准。
