# 执行提示词 · EXPLORE-RETIRE-001 · 全量切换至 V2 与旧 Crawl Frontier / Fake Workflow 安全退役

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-RETIRE-001.md`

- **波次**：Wave 4A（最终清场收口，单 Agent 串行）
- **前置**：Wave 3 的 `EXPLORE-API-001` 与 `EXPLORE-WEB-001` 必须**全部已实际合入 `origin/main` 且普通 CI 绿灯**
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-retire -b codex/explore-retire origin/main`

## 目标

在 Exploration V2 已全链路合入并通过 CI 后，安全完成切流与清场：迁移所有残留调用点，整段删除旧版 45,910 行 NestJS 直译后端 6 包和 5,203 行前端双巨石（包括用户明确拍板取消的 ReactFlow 假 DAG 画布 `CrawlWorkflowStudio`），并确保全仓编译、合约测试与前端覆盖率全部绿灯。

## 执行步骤（严格按序核查）

### 1. 迁移全仓剩余调用点（先用 `git grep` 确认清单）
- **新闻源后端调度**：`apps/api-go/internal/newssourcescheduler/` 彻底移除对 `crawlworkflow.CompiledNewsSourceOverlay` 的依赖，统一走 `exploration/delivery.NewsSourceTriggerAdapter`（并更新其单测与 `cmd/api/news_source_scheduler.go`）。
- **新闻源前端管理台**：`apps/web/app/(app)/admin/ops/news-sources/`（含 `use-news-sources-data.ts`、`news-sources-modals.tsx` 及 `*.test.tsx`）移除对 `admin/crawl-frontier/workflows` 的请求与旧工作流绑定控件，改为绑定 `/api/admin/exploration/missions`（探索任务绑定下拉框）。
- **Crawl Worker 清理**：`apps/api-go/internal/crawlworker/` 与 `apps/api-go/cmd/api/crawl_worker.go`（及 `crawl_worker_test.go`）移除 `FrontierNodeProcessor` 字段与 `jobKind == "frontier_node"` 执行分支（普通 `CrawlTask` 抓取逻辑完全保留不动）。
- **Crawl Execution 清理**：检查 `apps/api-go/internal/crawlexecution/frontier_export.go`；确认全仓无其他调用者后整文件删除。
- **新闻源 Preview 路由保留检查**：检查 `apps/api-go/cmd/api/crawl_discovery.go` 与 `internal/crawlstrategyruns/preview*.go`——`GET /api/admin/news-sources/:id/preview` 仍被新闻源管理台使用！将其依赖的极简预览服务迁移到独立小包（或 `internal/newssources`）脱离 `crawlworkflow`/`crawlfrontierruns`/`crawlstrategyruns`，确保该路由 100% 继续可用且权限/契约不变。
- **LLM 日志面板**：`apps/web/components/settings/llm-request-logs-panel.tsx` 将 `frontierNodeId`/`frontierRunId` 扩展/更新支持 `explorationRunId`/`explorationNodeId` 深链展示。

### 2. 删除旧后端 6 个遗留包与旧接线
- 整目录删除：
  - `apps/api-go/internal/crawlfrontierllm/`
  - `apps/api-go/internal/crawlfrontiernode/`
  - `apps/api-go/internal/crawlfrontierruns/`
  - `apps/api-go/internal/crawlworkflow/`
  - `apps/api-go/internal/crawlstrategyruns/`
  - `apps/api-go/internal/crawlprofile/`
- 删除旧接线与旧路由文件：
  - `apps/api-go/cmd/api/{crawl_frontier_llm.go,crawl_frontier_runs.go,crawl_frontier_writes.go,crawl_profiles.go,crawl_workflows.go}`
  - `apps/api-go/internal/httproute/{crawl_frontier_runs_routes*.go,crawl_frontier_writes_routes*.go,crawl_profiles_routes*.go,crawl_workflows_routes*.go}`（同步清理 `crawl_discovery_routes*.go` 中已下线的 `trial-run` 与 `replay` 两条路由，保留 `news-sources/:id/preview`）
  - 从 `apps/api-go/cmd/api/main.go` 与 `apps/api-go/internal/httproute/all_routes.go` 移除旧注册调用；
  - 清理 `apps/api-go/internal/crawlqueue/frontier_enqueue.go` 与 `frontier_enqueue_test.go`（确认普通任务队列完全不受影响）；
  - 同步清理 `apps/api-go/internal/apidocs/openapi.snapshot.json` 与 `apps/api-go/contracts/auth-matrix.json` 中已移除的 `/api/admin/crawl-frontier/*` 条目，确保 `internal/httproute/contract_registration_test.go` 全绿。

### 3. 删除旧前端巨石并保留兼容重定向
- 删除：
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-frontier-console.tsx`
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-workflow-studio.tsx`
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-workflow-view-model.ts`
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-frontier-diagnostics.ts`
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-frontier-diagnostics.test.ts`
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-frontier-access.ts`
  - `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-frontier-content.tsx`
- 将 `apps/web/app/(app)/admin/ops/crawl-frontier/page.tsx` 替换为 `redirect("/admin/ops/exploration")`，保障旧链接平滑跳转；
- 从 `apps/web/app/(app)/admin/ops/ops-content.tsx` 移除旧 `crawl-frontier` 重复卡片；
- 用 `git grep '@xyflow/react'` 检查全仓：如无其他页面使用，在 PR 描述中注明可按需后续清理依赖（不擅自破坏 `pnpm-lock.yaml` 除非同步更新锁文件且 CI 通过）。

### 4. 数据库表安全策略（严禁破坏性 DROP）
- **本任务不做 `DROP TABLE`**：`packages/db/prisma/schema.prisma` 中原有的 `CrawlSiteProfile*`、`CrawlFrontier*`、`CrawlStrategyWorkflow*` 模型仅在上方添加 `/// @deprecated Replaced by Exploration V2` 注释，保留历史表数据与安全回滚余地。

## 交付检查
1. 全仓 `git grep -E 'crawlfrontier|crawlworkflow|crawlstrategyruns|crawlprofile'` 确认 `apps/` 下零业务代码残留。
2. `gofmt -w` 格式化改动的 Go 文件；提交中文规范信息并创建 Ready PR。
3. 以 GitHub Actions 普通 CI 精确 `headSha` 全绿作为验收标准，在 PR 与 `tasks/EXPLORE-RETIRE-001.md` 中统计净删代码行数与剩余事项。
