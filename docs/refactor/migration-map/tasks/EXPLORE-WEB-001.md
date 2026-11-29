# EXPLORE-WEB-001 · Next.js 模块化 AI 自主探索控制台 UI、i18n 与 Vitest 行为测试

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-WEB-001.prompt.md)

## 任务记录

- 状态：`planned`（提示词已生成，未认领）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 3B（按总架构第三节锁定契约，可与 `EXPLORE-API-001` 完全并行，零文件冲突）。
- 前置：`EXPLORE-CORE-001`（或直接基于锁定契约与 Wave 3A 并行）。
- 分支：`codex/explore-web`；worktree：`/Users/oo/project/newwei-explore-web`。
- 独占范围：`apps/web/app/(app)/admin/ops/exploration/**`、`apps/web/app/(app)/admin/ops/ops-content.tsx`、`apps/web/lib/locales/{zh,en}.json`（仅追加 `exploration` 命名空间）。
- 验证口径：静态自查 + Vitest 行为测试 + 普通 CI 精确 head（含 `lint`/`typecheck`/`@modular/web test -- --coverage`）；本机禁止运行构建/测试服务；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：
- 最终 head SHA：
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：
- 实际范围 / 排除项：
- 剩余问题：
