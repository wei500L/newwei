# EXPLORE-CORE-001 · V2 Prisma Schema、强类型领域契约与原子 MySQL 存储层

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-CORE-001.prompt.md)

## 任务记录

- 状态：`planned`（提示词已生成，未认领）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 1A（与 `EXPLORE-PREFILTER-001` 并行，零文件冲突）。
- 前置：无。
- 分支：`codex/explore-core`；worktree：`/Users/oo/project/newwei-explore-core`。
- 独占范围：`packages/db/prisma/schema.prisma`（仅追加 V2 模型与枚举）、`packages/db/prisma/migrations/*_add_exploration_v2/*`、`apps/api-go/internal/exploration/{domain,store}/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：
- 最终 head SHA：
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：
- 实际范围 / 排除项：
- 剩余问题：
