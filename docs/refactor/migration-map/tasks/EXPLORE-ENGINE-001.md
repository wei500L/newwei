# EXPLORE-ENGINE-001 · 统一状态机探索引擎（Observe → Plan → Act → Reflect）

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-ENGINE-001.prompt.md)

## 任务记录

- 状态：`planned`（提示词已生成，未认领）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 2B（与 `EXPLORE-PLANNER-001`、`EXPLORE-DELIVERY-001`、`EXPLORE-QUEUE-001` 4 路并行，零文件冲突）。
- 前置：`EXPLORE-CORE-001`、`EXPLORE-PREFILTER-001`。
- 分支：`codex/explore-engine`；worktree：`/Users/oo/project/newwei-explore-engine`。
- 独占范围：`apps/api-go/internal/exploration/engine/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：
- 最终 head SHA：
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：
- 实际范围 / 排除项：
- 剩余问题：
