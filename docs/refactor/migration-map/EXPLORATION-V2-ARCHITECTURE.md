# AI 自主探索系统重构总架构（Crawl Frontier V1 → Exploration Engine V2）

- **规划基线**：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`（2026-11-29）
- **审查方式**：纯静态源码审查；每条诊断均已核对对应包、函数符号与行号。
- **用户已确认的关键架构决策（2026-11-29）**：
  1. **彻底取消 ReactFlow 假 DAG 画布（`CrawlWorkflowStudio`）**：不再保留静态拍平的假工作流，重构为「`ExplorationMission`（探索目标 + 预算护栏） + `SiteBlueprint`（站点认知蓝图/记忆） + 实时 AI 推理时间线」。
  2. **探索产出默认自动直通新闻主流水线**：新 Mission 的 `deliveryPolicy.autoIngestToItems` 默认值为 `true`，经正文质量门控达标的文章自动幂等送入 `itemsingest` → `newspipeline`（清洗/分类/去重/事件聚类/知识图谱），同时支持关闭自动入库或手动单条补录。
  3. **按仓库规划规范拆分为多 Agent 零冲突并行任务**：所有任务遵循 [EXPLORE-COMMON](tasks/EXPLORE-COMMON.md) 纪律，分 4 个波次共 9 个任务独立 worktree 交付。

---

## 一、现网系统深度诊断（45,910 行后端 + 5,203 行前端双巨石）

现网 AI 自主探索系统分散在 6 个后端包（`crawlprofile`、`crawlworkflow`、`crawlstrategyruns`、`crawlfrontierruns`、`crawlfrontierllm`、`crawlfrontiernode`，共 45,910 行）与 2 个前端巨石文件（`crawl-frontier-console.tsx` 2,770 行、`crawl-workflow-studio.tsx` 2,433 行）。静态审查核实出 **7 项根本性架构陈旧与逻辑缺陷**：

| 编号 | 结构性问题 | 源码证据（基线 `5a0819e6`） | 实际危害 |
|---|---|---|---|
| **A1** | **假 DAG 工作流与双轨执行引擎割裂** | `crawlworkflow/bound_version.go:137-229` `CompileProfileOverlay`；`crawlstrategyruns/runtime.go:128-235` `TrialRunWorkflow`；`crawlfrontiernode/execute.go:28-202` `executeLayeredNode` | 前端画布的 `branch`/`content-filter`/边拓扑在生产根本不执行，只是拍平成静态 JSON 补丁叠回 `CrawlSiteProfile`；试运行与生产运行走两套不同引擎，且充斥 `legacy.frontier_node`/`legacy_profile` 桥接残骸。 |
| **A2** | **伪自主探索：静态四层树 + 盲打分 AI，缺乏上下文感知与多轮规划** | `crawlfrontierllm/llm_judge.go:33-38,112-202` `JudgeCandidates`；`crawlfrontiernode/discover.go:89-200` `extractCandidates`；`crawlfrontierllm/materialize.go:52-97` `shouldUseSyntheticList`；`crawlprofile/config.go:22-31` | 写死 `home → category → list → article`；默认词表纯英文（`breaking/live/war/...`）导致中文新闻站信号失效；LLM 盲看 URL 和锚文本，看不到页面 DOM 结构/正文密度/链接簇分布，无法动态规划或饱和早停。 |
| **A3** | **探索产出是信息孤岛：永远不进入新闻主流水线** | `crawlexecution/frontier_export.go:13,137-140` `PersistFrontierResults`；`crawlfrontierllm/learn.go:798-833` | 持久化强制 `ingestToItems = false`，探索抓回的文章不进入 `itemsingest` → `newspipeline`；且必须挂靠合成 `CrawlTask` 壳（`config.frontier=true`），半路失败会留下孤儿任务被普通 worker 误抓。 |
| **A4** | **自学习闭环（Shadow Profile）昂贵且失准** | `crawlfrontierllm/llm_learn.go:108-208` `buildLearningSnapshot`；`crawlfrontierllm/learn.go:122-259,262-329,335-366` | 事后仅喂给 LLM 最多 12 条文章 URL + 24 条节点 URL 盲猜正则；靠全表扫描 `isActive=0` 找影子画像；需跑 3 轮全量 Shadow Run 验证且只看数量差（`articleLift`/`noiseReduction`），不评估实际正文提取质量。 |
| **A5** | **吞吐卡死在单线程 1 QPS 与全局内存熔断误伤** | `crawlfrontierllm/worker.go:49-55`；`crawlfrontierllm/llm.go:31-35,126-155` | `frontier-llm-judge`/`frontier-llm-learn` 硬编码 `Concurrency: 1` + `1 req / 1000ms`；熔断器按 `purpose` 在进程内存中全局共享，单个租户 3 次 JSON 解析失败即熔断全平台 5 分钟。 |
| **A6** | **NestJS 直译“伪 JS 动态对象灾难”与上帝包耦合** | `crawlfrontierllm/object.go:18-150` `Object`；`jsvalue.go`；`jsnumber.go`；`crawlfrontierllm/workflow.go:39-67` `AppendEvent`；`crawlfrontierllm/refresh.go:20-227` `refreshRunStatus` | 大量使用动态 `Object`/`NewObjectFromPairs`/`jsTruthy` 模拟 JS `Record<string, unknown>`；`crawlfrontierllm` 沦为上帝包；URL 规范化/打分器复制 3~4 份；每完成一节点即全量扫节点重算 Run 统计；`AppendEvent` 用 `SELECT COUNT(*)` 无事务算序号并发必撞车。 |
| **A7** | **前端双巨石文件与运维认知过载** | `apps/web/app/(app)/admin/ops/crawl-frontier/crawl-frontier-console.tsx`（2,770 行）；`crawl-workflow-studio.tsx`（2,433 行） | 50+ 晦涩底层字段与假 DAG 画布暴露给运维，无法以“目标 + 预算护栏 + 自动入库”的直观心智操作。 |

---

## 二、新一代逻辑架构：Exploration Engine V2

目标：**单一状态机引擎 + 100% Go 具名强类型 + 上下文感知 AI 规划官 + 证据门控站点记忆（带漂移自动降级） + 直通 `itemsingest` 流水线**。

```mermaid
flowchart TD
    UI["Exploration Console UI (/admin/ops/exploration)\nMission 向导 / 实时 AI 推理图谱 / 蓝图记忆 / 已发现文章"]
    API["REST + SSE API (/api/admin/exploration/*)\ninternal/exploration/api"]

    subgraph V2["Exploration Engine V2 (apps/api-go/internal/exploration)"]
        Domain["domain + store\n强类型实体 / CAS状态机 / 原子预算账本 / 蓝图版本"]
        Extract["extract\nURL规范化 / DOM链接簇摘要 / 中英双语预筛 / 反爬识别"]
        Engine["engine (Production / DryRun / Replay 共用单一引擎)\nObserve → Plan → Act → Reflect → Deliver"]
        Planner["planner\n上下文感知AI规划官 / 租户级熔断 / 证据门控记忆学习 / 漂移检测"]
        Queue["queue\n高并发BullMQ Worker / Redis ZSET优先前沿 / SSE事件广播"]
        Delivery["delivery\n中英正文质量门控 / itemsingest幂等直通桥 / NewsSource适配"]
    end

    Crawl4AI["Crawl4AI REST /crawl\n(严禁传递LLM提取参数)"]
    Sitemap["crawlmetadata.Discovery\n(Robots / Sitemap / RSS快通道)"]
    LiteLLM["litellmcompat.Client + llmlogs"]
    Pipeline["itemsingest → newspipeline\n(清洗 / 分类 / 去重 / 事件聚类 / KG)"]

    UI --> API --> Domain
    API --> Queue
    API --> Engine
    Queue --> Engine
    Engine --> Extract
    Engine --> Planner --> LiteLLM
    Engine --> Crawl4AI
    Engine --> Sitemap
    Engine --> Delivery --> Pipeline
    Engine --> Domain
```

### 核心机制设计要点

1. **单一状态机（`Observe → Plan → Act → Reflect`）**：
   - `mode = production` 与 `mode = dry_run` / `replay` 执行**完全同一套引擎代码**（`engine.Runner`）。`dry_run` 仅收窄预算上限并跳过真实外部入库，但完整产出 `ExplorationStep` 推理轨迹供调试。
   - **彻底取消合成 `CrawlTask` 壳**：`ExplorationRun` 为一等公民，直接管理生命周期（`pending → planning → exploring → reflecting → completed | failed | canceled | budget_exhausted`，支持 `paused`）。
2. **上下文感知 AI 规划（Cluster-Level Planning）**：
   - `extract.BuildPageDigest` 将单页数百条原始链接按 URL 路径模板与 DOM 区域压缩为 **5–12 个 `LinkCluster`**，并附带正文字符数、链接密度、中英双语启发式分、反爬信号。
   - `planner.AIPlanner` 复用共享 `internal/litellmcompat.Client`（禁止自写 LiteLLM HTTP 代码），输入页面结构摘要 + 任务目标 + 剩余预算，输出簇级决策、策略动作（`continue` / `focus_articles` / `expand_hubs` / `backoff_challenge` / `stop_saturated`）及可选行内蓝图线索。
   - 按 `(orgId, purpose)` 隔离熔断器；任一异常自动确定性降级到双语启发式规则（`decisionSource = "heuristic_fallback"`）。
3. **证据门控蓝图记忆 + 站点漂移自动保护（替代 3× Shadow Run）**：
   - `Reflect` 阶段基于本次 Run 的**真实文章质量分、入库有效率、节点错误/反爬率**评估，产出带 `diffSummary` 的 `ExplorationBlueprintVersion(status = candidate)`。
   - 满足 `AutoPromote` 门控（最小交付文章数、最低平均质量分、最大错误率）方可自动晋升为 `active`；否则保留为 `candidate` 由人工一键批准或回滚。
   - **站点改版漂移保护**：若 `active` 蓝图连续 2 次运行出现高错误/反爬率或文章产出骤降（`articlesDelivered == 0 && pagesFetched >= 5` 或错误率 > 0.5），引擎自动降低其 `reliabilityScore`、标记漂移事件，并在下次运行回退 `auto` 种子发现 + 全量 AI 规划重新学习。
4. **默认自动直通 `itemsingest`**：
   - `DeliveryPolicy.AutoIngestToItems` 默认为 `true`。经中英文正文质量门控达标的文章直接调用 `itemsingest.Service.Create`（按 `orgId` + 规范化 URL 幂等去重），立即进入 `newspipeline`；节点记录 `deliveredItemId` 供前端一键跳转。

---

## 三、唯一 API 与 SSE 契约源（Wave 3A / Wave 3B 并行锁定）

> 本节是 `EXPLORE-API-001`（后端）与 `EXPLORE-WEB-001`（前端）并行开发的**唯一契约事实源**。字段名采用 camelCase JSON，时间字段为 RFC3339 毫秒 UTC 字符串，权限沿用 `crawl.read` / `crawl.write` / `items.write`，所有接口强制按认证身份的 `orgId` 隔离（跨租户或不存在一律返回 `404`）。

### 1. REST 路由表（前缀 `/api/admin/exploration`）

| # | Method & Path | 权限 | 状态码 | Request / Query | Response 结构 |
|---|---|---|---|---|---|
| 1 | `GET /missions` | `crawl.read` | 200 | `?search=&isActive=` | `{ items: ExplorationMissionDTO[] }` |
| 2 | `POST /missions` | `crawl.write` | 201 | `CreateMissionRequest` | `ExplorationMissionDTO` |
| 3 | `GET /missions/:id` | `crawl.read` | 200 | — | `ExplorationMissionDTO` |
| 4 | `PATCH /missions/:id` | `crawl.write` | 200 | `UpdateMissionRequest` | `ExplorationMissionDTO` |
| 5 | `DELETE /missions/:id` | `crawl.write` | 204 | — | 空响应体 |
| 6 | `POST /missions/:id/run` | `crawl.write` | 201 | `TriggerMissionRunRequest` | `ExplorationRunDTO` |
| 7 | `POST /runs` | `crawl.write` | 201 | `CreateAdHocRunRequest` | `ExplorationRunDTO` |
| 8 | `GET /runs` | `crawl.read` | 200 | `?missionId=&status=&mode=&search=&limit=&offset=` | `{ items: ExplorationRunDTO[], total: number }` |
| 9 | `GET /runs/:id` | `crawl.read` | 200 | — | `ExplorationRunDetailDTO` |
| 10 | `GET /runs/:id/nodes` | `crawl.read` | 200 | `?status=&kind=&problemsOnly=&search=&limit=&offset=` | `{ items: ExplorationNodeDTO[], total: number }` |
| 11 | `GET /runs/:id/steps` | `crawl.read` | 200 | `?phase=` | `{ items: ExplorationStepDTO[] }` |
| 12 | `GET /runs/:id/stream` | `crawl.read` | 200 | SSE (`text/event-stream`) | 见下方 SSE 事件格式 |
| 13 | `POST /runs/:id/pause` | `crawl.write` | 200 | — | `ExplorationRunDTO` |
| 14 | `POST /runs/:id/resume` | `crawl.write` | 200 | — | `ExplorationRunDTO` |
| 15 | `POST /runs/:id/cancel` | `crawl.write` | 200 | — | `ExplorationRunDTO` |
| 16 | `POST /runs/:id/retry-failed` | `crawl.write` | 200 | — | `{ retriedCount: number, run: ExplorationRunDTO }` |
| 17 | `POST /nodes/:id/deliver` | `crawl.write` + `items.write` | 200 | — | `DeliverNodeResponse` |
| 18 | `GET /blueprints` | `crawl.read` | 200 | `?search=&status=&matchHost=` | `{ items: ExplorationBlueprintDTO[] }` |
| 19 | `GET /blueprints/:id` | `crawl.read` | 200 | — | `ExplorationBlueprintDetailDTO` |
| 20 | `POST /blueprints` | `crawl.write` | 201 | `CreateBlueprintRequest` | `ExplorationBlueprintDTO` |
| 21 | `PATCH /blueprints/:id` | `crawl.write` | 200 | `UpdateBlueprintRequest` | `ExplorationBlueprintDTO` |
| 22 | `POST /blueprints/:id/versions/:version/approve` | `crawl.write` | 200 | — | `ExplorationBlueprintDetailDTO` |
| 23 | `POST /blueprints/:id/versions/:version/rollback` | `crawl.write` | 200 | — | `ExplorationBlueprintDetailDTO` |

### 2. 核心 JSON Payload 契约

- `BudgetGuardrailsDTO`:
  ```json
  {
    "maxPages": 40,
    "maxDepth": 3,
    "maxLlmCalls": 12,
    "maxTokens": 40000,
    "maxZeroYieldBatches": 3,
    "maxConcurrency": 3,
    "timeBudgetSeconds": 300,
    "domainScope": "registrable_domain",
    "robotsPolicy": "respect",
    "freshnessWindowHours": 72
  }
  ```
- `DeliveryPolicyDTO`（**注意：`autoIngestToItems` 默认 `true`**）：
  ```json
  {
    "autoIngestToItems": true,
    "minArticleQualityScore": 0.55,
    "minContentChars": 200,
    "requireTitle": true,
    "newsSourceId": null
  }
  ```
- `BudgetUsageDTO`：`{ pagesFetched, llmCallsUsed, tokensUsed, zeroYieldBatches, elapsedSeconds }`
- `RunCountersDTO`：`{ totalNodes, queuedNodes, completedNodes, failedNodes, skippedNodes, articlesFound, articlesDelivered, articlesRejected }`
- `DeliverNodeResponse`：`{ nodeId, delivered, alreadyExists, itemId, qualityScore, rejectReasons }`
- **SSE 事件格式**（`GET /api/admin/exploration/runs/:id/stream`）：
  - `event: step` → `data: ExplorationStepDTO`
  - `event: state` → `data: { runId, status, stopReason, budgetUsage, counters, updatedAt }`
  - `event: done` → `data: { runId, status, stopReason, finishedAt }`
  - 每 20 秒发送 `: heartbeat\n\n` 保活。

---

## 四、4 波次 9 任务并行编排与零冲突矩阵

| 波次 | 任务 ID | Worktree Slug | 独占写入边界 | 前置依赖 |
|---|---|---|---|---|
| **1A** | [EXPLORE-CORE-001](tasks/EXPLORE-CORE-001.md) | `explore-core` | `packages/db/prisma/schema.prisma`（仅追加）、`packages/db/prisma/migrations/*_add_exploration_v2/*`、`internal/exploration/{domain,store}/**` | 无 |
| **1B** | [EXPLORE-PREFILTER-001](tasks/EXPLORE-PREFILTER-001.md) | `explore-prefilter` | `internal/exploration/extract/**` | 无 |
| **2A** | [EXPLORE-PLANNER-001](tasks/EXPLORE-PLANNER-001.md) | `explore-planner` | `internal/exploration/planner/**` | Wave 1 (`CORE` + `PREFILTER`) |
| **2B** | [EXPLORE-ENGINE-001](tasks/EXPLORE-ENGINE-001.md) | `explore-engine` | `internal/exploration/engine/**` | Wave 1 (`CORE` + `PREFILTER`) |
| **2C** | [EXPLORE-DELIVERY-001](tasks/EXPLORE-DELIVERY-001.md) | `explore-delivery` | `internal/exploration/delivery/**` | Wave 1 (`CORE`) |
| **2D** | [EXPLORE-QUEUE-001](tasks/EXPLORE-QUEUE-001.md) | `explore-queue` | `internal/exploration/queue/**` | Wave 1 (`CORE`) |
| **3A** | [EXPLORE-API-001](tasks/EXPLORE-API-001.md) | `explore-api` | `internal/exploration/api/**`、`internal/httproute/{exploration_routes*.go,all_routes.go}`、`cmd/api/{exploration.go,main.go}`、`internal/newssourcescheduler/**`、`openapi.snapshot.json`、`auth-matrix.json` | Wave 2 全部 4 项 |
| **3B** | [EXPLORE-WEB-001](tasks/EXPLORE-WEB-001.md) | `explore-web` | `apps/web/app/(app)/admin/ops/exploration/**`、`ops-content.tsx`、`apps/web/lib/locales/{zh,en}.json`（仅追加 `exploration`） | Wave 1 (`CORE`，按第三节锁定契约可与 3A 完全并行) |
| **4A** | [EXPLORE-RETIRE-001](tasks/EXPLORE-RETIRE-001.md) | `explore-retire` | 迁移 `news-sources` 引用 + 删除旧 6 个后端包与 2 个前端巨石 + 清理旧接线与合约 | Wave 3 全部 2 项 |
