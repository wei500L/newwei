# EXPLORE-API-001 · Exploration V2 REST + SSE API、网关接线与合约对齐

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-API-001.prompt.md)

## 任务记录

- 状态：`planned`（提示词已生成，未认领）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 3A（与前端 `EXPLORE-WEB-001` 并行，零文件冲突）。
- 前置：Wave 2 全部 4 项（`EXPLORE-PLANNER-001`、`EXPLORE-ENGINE-001`、`EXPLORE-DELIVERY-001`、`EXPLORE-QUEUE-001`）。
- 分支：`codex/explore-api`；worktree：`/Users/oo/project/newwei-explore-api`。
- 独占范围：`apps/api-go/internal/exploration/api/**`、`apps/api-go/internal/httproute/{exploration_routes*.go,all_routes.go}`、`apps/api-go/cmd/api/{exploration.go,main.go}`、`apps/api-go/internal/newssourcescheduler/**`、`apps/api-go/internal/apidocs/openapi.snapshot.json`、`apps/api-go/contracts/auth-matrix.json`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：
- 最终 head SHA：
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：
- 实际范围 / 排除项：
- 剩余问题：
