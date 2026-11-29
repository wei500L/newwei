# 执行提示词 · EXPLORE-WEB-001 · Next.js 模块化 AI 自主探索控制台 UI、i18n 与 Vitest 行为测试

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`（**严格对齐第三节锁定的 REST + SSE JSON 契约**）
- `docs/refactor/migration-map/tasks/EXPLORE-WEB-001.md`
- `apps/web/app/(app)/admin/ops/ops-content.tsx`
- 现有页面原语：`apps/web/components/{page-header.tsx,kpi-strip.tsx,filter-bar.tsx,section-header.tsx,chart-empty-state.tsx}` 与 `apps/web/lib/api-client.ts`

- **波次**：Wave 3B（与后端 `EXPLORE-API-001` 完全并行，零文件冲突）
- **前置**：无硬编译前置（严格遵循锁定契约；建议在 Wave 1 合入后启动）
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-web -b codex/explore-web origin/main`

## 目标

彻底告别旧版 2,770 行 `crawl-frontier-console.tsx` + 2,433 行 `crawl-workflow-studio.tsx` 双巨石与 ReactFlow 假 DAG 画布，在 `/admin/ops/exploration` 构建**模块化（单文件 < 400 行）、目标驱动、AI-First** 的新一代自主探索控制台：
1. **不再包含任何 ReactFlow DAG 编辑器**；
2. 用户以「种子 URL + 探索目标提示词 + 预算护栏预设 + 自动送入新闻流水线开关（默认开启）」发起试探（Dry Run）或正式自主探索；
3. 实时展示 `Observe → Plan → Act → Reflect → Deliver` AI 推理时间线与实时预算进度（通过 SSE `/runs/:id/stream` 订阅，断连回退刷新）；
4. 独立「站点蓝图记忆」视图展示 AI 基于真实证据学习出的候选版本 Diff、健康度/漂移告警、一键批准晋升与历史回滚；
5. 独立「已发现文章」视图展示正文质量分、自动入库 `deliveredItemId` 跳转链接，以及未入库文章的一键手动送入流水线。

## 允许修改/新增的文件（严格边界）

1. 新增 `apps/web/app/(app)/admin/ops/exploration/**`：
   - `page.tsx`：Next.js 页面入口
   - `exploration.types.ts`：严格对齐锁定契约的全部 TypeScript 枚举与接口（开启 strict mode，导出符号显式类型，禁止 `any`）
   - `use-exploration-api.ts`：数据加载、操作回调（create/run/pause/resume/cancel/retry/deliver/approve/rollback）与 SSE 实时事件流 Hook（组件卸载时务必 abort/close）
   - `exploration-console.tsx`：主页面壳（`PageHeader` + `KpiStrip` + 3 个 Tab：`运行记录 Runs` / `探索任务 Missions` / `站点蓝图记忆 Blueprints` + 顶部“新建 AI 探索”主按钮）
   - `mission-launcher-drawer.tsx`：极简目标驱动创建/启动抽屉：
     - 3 步表单：种子 URL（多行）→ 探索目标 `goalPrompt` + 主题关键词 → 预算预设卡片（`轻量试探 10页` / `标准采集 40页` / `深度探索 120页`，可折叠展开高级护栏）+ **“达标文章自动进入新闻流水线” Switch（默认 `true`）**
     - 底部双 CTA：“干跑试探 (Dry Run)”与“启动正式探索”
   - `run-detail-drawer.tsx`：运行详情抽屉，组合以下 3 个独立子组件：
     - `ai-reasoning-timeline.tsx`：按 `sequence` 展示 AI 每一步 `phase` 徽标、策略动作（`continue`/`focus_articles`/`backoff_challenge`/`stop_saturated`）、决策理由、耗时与 Token 消耗
     - `run-frontier-nodes-panel.tsx`：探索节点列表（支持按状态/类型/仅问题节点/关键词筛选，清晰展示决策来源 `ai` / `heuristic_fallback` / `rule`、置信度与链接簇）
     - `discovered-articles-tab.tsx`：已发现文章表格（标题、正文质量分、入库状态标签、已入库跳转 `/items/${deliveredItemId}`、未入库提供“手动入库”按钮调用 `POST admin/exploration/nodes/${id}/deliver`）
     - 抽屉顶部展示实时预算条（页数/LLM 次数/Token）与控制按钮（暂停/恢复/取消/重试失败节点）
   - `blueprint-memory-panel.tsx`：站点蓝图记忆面板（列表展示 `status` 含 `degraded` 漂移警告、`reliabilityScore`、待审核 `candidate` 提示；点击打开版本详情与 Diff 对比抽屉，提供“批准晋升”与“回滚”按钮）
   - `exploration-console.test.tsx` & `blueprint-memory-panel.test.tsx`：Vitest + Testing Library + jsdom 用户行为测试（mock `createApiClient`，覆盖：新建任务默认 `autoIngestToItems=true`、发起 Dry Run 与正式 Run、查看 AI 推理时间线与预算耗尽状态、暂停/取消运行、手动补录文章入库、批准候选蓝图与版本回滚）。
2. `apps/web/app/(app)/admin/ops/ops-content.tsx`：仅追加指向 `/admin/ops/exploration` 的入口卡片（保留旧卡片待 Wave 4 移除）。
3. `apps/web/lib/locales/zh.json` 与 `apps/web/lib/locales/en.json`：仅在顶层追加 `"exploration"` 命名空间完整中英文文案，**严禁改动或重排其他既有键**。

**禁止触碰**：`apps/web/app/(app)/admin/ops/crawl-frontier/**`、`apps/api-go/**`。

## 工程与 UI 规范
- 使用项目现有语义 CSS 变量与 Ant Design Token（确保亮/暗色主题均清晰可读，禁止写死亮色 hex 背景）。
- 遵循 `AGENTS.md`：只写用户可见行为测试，禁止源码文本扫描或实现快照测试。
- 提交中文规范信息并创建 Ready PR，确保普通 CI 中 `lint`、`typecheck`、`@modular/web test -- --coverage` 全绿，并更新 `tasks/EXPLORE-WEB-001.md` 交付记录。
