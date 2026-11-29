# EXPLORE-RETIRE-001 · 全量切换至 V2 与旧 Crawl Frontier / Fake Workflow 安全退役

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-RETIRE-001.prompt.md)

## 任务记录

- 状态：`planned`（提示词已生成，未认领）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 4A（收口清场，单 Agent 串行）。
- 前置：Wave 3 全部 2 项（`EXPLORE-API-001`、`EXPLORE-WEB-001`）。
- 分支：`codex/explore-retire`；worktree：`/Users/oo/project/newwei-explore-retire`。
- 独占范围：迁移 `news-sources` 引用 + 删除旧 6 个后端包（45.9k 行）与 2 个前端巨石（5.2k 行） + 清理旧接线、队列生产分支与合约快照。
- 验证口径：静态自查 + 全仓零残留 grep 核对 + 普通 CI 精确 head；本机禁止运行构建/测试；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：
- 最终 head SHA：
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：
- 实际范围 / 排除项：
- 剩余问题：
