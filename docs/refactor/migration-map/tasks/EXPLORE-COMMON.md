# EXPLORE 系列通用执行纪律（AI 自主探索系统 V2 重构）

`EXPLORE-*` 系列任务实施 [AI 自主探索系统重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) 中的新一代目标驱动探索架构（Exploration Engine V2）。**开工、worktree、静态检查、CI 验证、提交与 Ready PR 纪律，与 [REFACTOR-COMMON](REFACTOR-COMMON.md) 和 [LOGIC-COMMON](LOGIC-COMMON.md) 完全一致**，开工前先完整通读这两份文档。下面仅列出 `EXPLORE-*` 系列的专属硬约束：

## 一、架构与代码红线

1. **彻底告别旧套路（零依赖旧包）**：
   - 新包 `apps/api-go/internal/exploration/**` **严禁 import 任何旧 `crawlfrontier*`、`crawlprofile`、`crawlworkflow`、`crawlstrategyruns` 包**。
   - **严禁引入 `crawlfrontierllm.Object`、`jsvalue`、`map[string]any`、`[]any`、`interface{}`** 承载业务实体、配置、决策或数据库 JSON 字段；必须使用具名强类型 Go Struct / Enum（仅未知第三方透传叶子允许 `json.RawMessage`）。
2. **禁止向 Crawl4AI 传递 LLM 提取配置**：
   - 所有调用 `internal/crawl4ai` 的请求必须保持确定性网页抓取（禁止设置 `extraction_strategy` / `llm_config` / `LLMExtractionStrategy`）；所有 AI 规划与反思学习均在后端通过 `internal/litellmcompat.Client` 完成，并记录 `llmlogs`。
3. **强制租户隔离与 RBAC**：
   - MySQL 查询/更新/删除、Redis key（包含 `orgId` 段）、BullMQ job data（必须含 `orgId` 字段满足 `bullmq.OrgIDFromData`）、SSE 订阅广播与 HTTP Handler 全部必须绑定 `orgId`。跨租户 ID 与不存在 ID 一律返回相同 404，防止越权探测。
4. **用户已拍板的默认行为**：
   - 取消 ReactFlow DAG 工作流画布（Wave 4 彻底移除 `CrawlWorkflowStudio`），V2 不引入任何 DAG 画布或假工作流编译层。
   - `DeliveryPolicy.AutoIngestToItems` 默认值为 **`true`**（经质量门控达标的文章自动送入 `itemsingest` → `newspipeline`）。
   - 用“证据门控在线记忆更新 + 站点漂移自动降级”替代旧版 3× Shadow Run。
5. **契约唯一事实源**：
   - Wave 3 的 `EXPLORE-API-001` 与 `EXPLORE-WEB-001` 严格遵守 [总架构文档第三节](../EXPLORATION-V2-ARCHITECTURE.md#三唯一-api-与-sse-契约源wave-3a--wave-3b-并行锁定) 的路径、权限、字段名与 SSE 格式，不得单方面改名或破坏字段语义。

## 二、波次并行与零冲突边界

- 同波次任务严格只在各自提示词列出的“允许修改/新增文件”范围内改动，不触碰其他并行任务的目录。
- 波次之间存在编译依赖：后一波次开工前必须核对所有前置任务已实际 merge 进 `origin/main`（`gh pr view <n> --json state,mergeCommit`）且普通 CI 成功。

## 三、测试与本机禁令

- 每个 Go 包必须提供针对状态转移、边界 clamp、租户隔离、故障降级与幂等性的单元测试（table-driven + fake 接口）；前端必须提供 Vitest + Testing Library 用户行为测试（禁止源码文本快照测试）。
- **本机验证禁令**：严格遵守仓库规划纪律——本机不运行 `go build` / `go test` / `go vet` / `pnpm test` / Docker / 服务，仅允许 `gofmt -w`（仅针对自己改动的文件）与 `grep`/`find` 静态核对；以 GitHub Actions 普通 CI 在**精确 `headSha`** 上的结果作为唯一运行证据（`gh run view <id> --json conclusion,headSha,jobs`，`skipped` 不算通过）。
- **注释与提交**：新增/修改 Go 注释用英文；Git 提交与 PR 描述用中文（emoji + `type(scope)`）；完成后填写对应 `tasks/EXPLORE-*.md` 的“交付记录”，不修改共享地图文件（`README.md`、`tasks/README.md`）。
