# 执行提示词 · EXPLORE-DELIVERY-001 · 正文质量门控、itemsingest 流水线直通桥与 NewsSource 适配

你在仓库 `wei500L/newwei`（本地 `/Users/oo/project/newwei`）工作。先完整读：
- `AGENTS.md`
- `docs/refactor/migration-map/PLANNING.md`
- `docs/refactor/migration-map/tasks/REFACTOR-COMMON.md`
- `docs/refactor/migration-map/tasks/LOGIC-COMMON.md`
- `docs/refactor/migration-map/tasks/EXPLORE-COMMON.md`
- `docs/refactor/migration-map/EXPLORATION-V2-ARCHITECTURE.md`
- `docs/refactor/migration-map/tasks/EXPLORE-DELIVERY-001.md`
- `apps/api-go/internal/exploration/domain/{types.go,config.go,contracts.go}`
- `apps/api-go/internal/itemsingest/{service.go,model.go,urlcomparison_export.go}`

- **波次**：Wave 2C（与 `EXPLORE-PLANNER-001`、`EXPLORE-ENGINE-001`、`EXPLORE-QUEUE-001` 并行）
- **前置**：`EXPLORE-CORE-001` 必须已合入 `origin/main` 且 CI 绿灯
- **Worktree**：`git worktree add /Users/oo/project/newwei-explore-delivery -b codex/explore-delivery origin/main`

## 目标

彻底解决旧系统 `crawlexecution/frontier_export.go:13` 强制 `ingestToItems = false` 导致的“AI 探索信息孤岛”问题：
1. 实现中英文兼容的文章正文质量门控（避免垃圾列表页、登录墙、空壳页污染新闻库，同时不误杀中文短快讯）；
2. 实现幂等 `ItemsIngestBridge`（`domain.DeliveryBridge`），默认在 `DeliveryPolicy.AutoIngestToItems == true` 时将达标文章直接送入现有 `itemsingest.Service.Create` → `ItemMeta` → `newspipeline`；
3. 支持前端对未入库文章执行单条手动补录（`DeliverNodeByID`）；
4. 提供 `NewsSourceTriggerAdapter`，为 Wave 3A 与 Wave 4 替换 `newssourcescheduler` 中的旧 `CompileNewsSourceOverlay` 铺路。

## 允许修改/新增的文件（严格边界）

仅新增 `apps/api-go/internal/exploration/delivery/**`：
- `quality.go`：
  - `func EvaluateArticleQuality(article domain.ExtractedArticle, policy domain.DeliveryPolicy) domain.ArticleQualityReport`
  - 剥离 Markdown 链接语法 `[text](url)` 与导航列表噪声后计算有效正文长度；中文内容按 rune 有效密度折算（1 个中文字符约等效 2.2 英文字符，确保 100 字中文快讯不被 `MinContentChars=200` 误杀）；
  - 检查标题存在性（`policy.RequireTitle`）、链接密度上限（> 0.55 判定为列表/导航页而非正文）、登录墙/订阅墙关键词（`subscribe to read`/`paywall`/`登录后查看全文` 等）；
  - 输出 `Score [0, 1]`、`Passed bool`、`EffectiveChars int`、`RejectReasons []string`。
- `bridge.go`：
  - 定义小接口 `ItemCreator`（匹配 `itemsingest.Service.Create(ctx, orgID, userID string, input itemsingest.CreateItemInput) (itemsingest.CreateItemResult, error)`）方便单测注入；
  - `type ItemsIngestBridge struct { store domain.Store; creator ItemCreator }`，实现 `domain.DeliveryBridge`：
    - `DeliverArticle(ctx, req domain.DeliverArticleRequest) (domain.DeliverArticleResult, error)`：
      1. 执行 `EvaluateArticleQuality`；未达标直接返回 `Delivered: false, QualityScore, RejectReasons`；
      2. 若 `req.DryRun` 或 `!req.Policy.AutoIngestToItems`（且非显式 `req.Force` 手动补录）：仅返回质量评分，不调用 `ItemCreator`；
      3. 构造 `itemsingest.CreateItemInput`（先仔细核对 `apps/api-go/internal/itemsingest/model.go` 与 `payload.go` 的精确字段要求，填入标题、正文、规范化来源 URL、发布时间、来源标记 `exploration_v2` 及溯源字段 `explorationRunId`/`explorationNodeId`/`newsSourceId`）；
      4. 幂等处理：若 `itemsingest` 命中重复 URL（利用 `itemsingest.ComparableURLVariants` 或 `CreateItemResult` 已有条目语义），返回 `Delivered: true, AlreadyExists: true, ItemID` 而非报错；
    - `DeliverNodeByID(ctx, orgID, actorID, nodeID string) (domain.DeliverArticleResult, error)`：
      1. 按 `(orgID, nodeID)` 查 `ExplorationNode`（跨租户返回 404 `domain.ErrNotFound`）；
      2. 若已存在 `DeliveredItemID`，幂等返回 `AlreadyExists: true`；
      3. 以 `Force: true` 执行入库并回写 `ExplorationNode.DeliveredItemID` 与原子递增 Run 的 `articlesDelivered`。
- `source_adapter.go`：
  - `type NewsSourceSnapshot struct { ID, OrgID, Name, URL, Language string; Keywords []string; ExplorationMissionID *string; MaxPages, MaxDepth int }`
  - `func BuildStartRunRequest(actorID string, source NewsSourceSnapshot) domain.StartRunRequest`：把新闻源转化为标准的 `ExplorationRun` 启动请求（默认开启 `AutoIngestToItems: true` 并绑定 `NewsSourceID: &source.ID`）。
- `delivery_test.go`：覆盖：
  - 英文长新闻与 120 字中文快讯均通过质量门控；
  - 导航高链接密度页、付费登录墙页、缺标题页被门控拦截；
  - `AutoIngestToItems=true` 正常调用 `ItemCreator` 并透传 `orgId`；
  - `DryRun=true` / `AutoIngestToItems=false` 不调用 `ItemCreator`；
  - `DeliverNodeByID` 跨租户 404、已入库节点幂等返回、未入库节点成功补录并回写节点 ID。

**禁止触碰**：`apps/api-go/internal/itemsingest/*`、`apps/api-go/internal/newssourcescheduler/*`、`apps/api-go/internal/crawlfrontier*`。

## 交付检查
- 核对 `itemsingest.CreateItemInput` 构造完全符合真实源码字段，无拼写或类型偏差。
- `gofmt -w` 格式化并推 Ready PR，记录普通 CI 精确 `headSha` 并更新 `tasks/EXPLORE-DELIVERY-001.md`。
