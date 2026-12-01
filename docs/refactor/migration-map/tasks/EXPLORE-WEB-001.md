# EXPLORE-WEB-001 · Next.js 模块化 AI 自主探索控制台 UI、i18n 与 Vitest 行为测试

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-WEB-001.prompt.md)

## 任务记录

- 状态：`merged`；[#195](https://github.com/wei500L/newwei/pull/195) → merge `9e8dc489ebbd60f56324e8687931945dbf066007`（2026-12-01）；最终分支 head `41b5c4523e4c` 普通 CI [46722911650](https://github.com/wei500L/newwei/actions/runs/46722911650) 4 主 job 全 success（2 regen skipped 不算通过）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 3B（按总架构第三节锁定契约，可与 `EXPLORE-API-001` 完全并行，零文件冲突）。
- 前置：`EXPLORE-CORE-001`（或直接基于锁定契约与 Wave 3A 并行）。
- 分支：`codex/explore-web`；worktree：`/Users/oo/project/newwei-explore-web`。
- 独占范围：`apps/web/app/(app)/admin/ops/exploration/**`、`apps/web/app/(app)/admin/ops/ops-content.tsx`、`apps/web/lib/locales/{zh,en}.json`（仅追加 `exploration` 命名空间）。
- 验证口径：静态自查 + Vitest 行为测试 + 普通 CI 精确 head（含 `lint`/`typecheck`/`@modular/web test -- --coverage`）；本机禁止运行构建/测试服务；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-web` / [#195](https://github.com/wei500L/newwei/pull/195) / Ready（非 draft，`MERGEABLE`）。
- 最终 head SHA：`1c16786c9924b32b25dfd9619197991dbafac546`（代码交付 head；本文件为随后的 docs-only 回填提交）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run [46720652259](https://github.com/wei500L/newwei/actions/runs/46720652259) `conclusion=success`，`headSha=1c16786c`；`verify` 作业内 `Lint` / `Typecheck` / `Web component tests with coverage` / `Build` 均 `success`，`vector-integration`、`api-go-user-settings-integration`、`globe-vendor` 均 `success`；`go-modules-regen`、`contract-baseline-regen` 为 label 条件触发的 `skipped`（不计入通过）。
- 实际范围 / 排除项：新增 `apps/web/app/(app)/admin/ops/exploration/**`（`page.tsx`、`exploration.types.ts`、`exploration-api.ts`、`use-exploration-api.ts`、`use-run-stream.ts`、`exploration-console.tsx`、`mission-launcher-drawer.tsx`、`run-detail-drawer.tsx`、`ai-reasoning-timeline.tsx`、`run-frontier-nodes-panel.tsx`、`discovered-articles-tab.tsx`、`blueprint-memory-panel.tsx` 及两个 `.test.tsx`；单文件 < 400 行、strict TS、无 `any`）；`ops-content.tsx` 仅追加 `exploration` 入口卡片；`lib/locales/{zh,en}.json` 仅追加顶层 `exploration` 命名空间（各 +231 行，en/zh 键完全对齐）。排除（未触碰）：`crawl-frontier/**`、`apps/api-go/**`，以及既有 `ops` 命名空间其余键。
- 剩余问题：无阻塞；待与后端 `EXPLORE-API-001` 联调。SSE 订阅 `/runs/:id/stream` 由后端负责 20s 心跳保活，前端在 `done`/断连时回退 REST 刷新；未连接真实 api-go / Crawl4AI / LiteLLM。
