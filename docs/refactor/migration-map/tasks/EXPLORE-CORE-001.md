# EXPLORE-CORE-001 · V2 Prisma Schema、强类型领域契约与原子 MySQL 存储层

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-CORE-001.prompt.md)

## 任务记录

- 状态：`pr_open`（Ready PR #190 已提交，等待合并）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 1A（与 `EXPLORE-PREFILTER-001` 并行，零文件冲突）。
- 前置：无。
- 分支：`codex/explore-core`；worktree：`/Users/oo/project/newwei-explore-core`。
- 独占范围：`packages/db/prisma/schema.prisma`（仅追加 V2 模型与枚举）、`packages/db/prisma/migrations/*_add_exploration_v2/*`、`apps/api-go/internal/exploration/{domain,store}/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-core`；[PR #190](https://github.com/wei500L/newwei/pull/190)（Ready，非 draft）；worktree `/Users/oo/project/newwei-explore-core`。
- 最终 head SHA（代码）：`4c01836abcb84559d28160b090540f17ccb7e563`（其后本交付记录为纯文档提交）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run `46312182468`，`conclusion=success`，`headSha=4c01836abcb84559d28160b090540f17ccb7e563`；`verify`、`vector-integration`、`api-go-user-settings-integration`、`globe-vendor` 均 success；`contract-baseline-regen`、`go-modules-regen` 为 skipped（不计通过）。首次 run `46311245854` 因序号单测 fake 返回值差 1 失败，已修复（`4c01836a`）后重跑通过。
- 实际范围：
  - `packages/db/prisma/schema.prisma`：仅追加 6 枚举（`ExplorationRunStatus/RunMode/NodeKind/NodeStatus/BlueprintStatus/StepPhase`）、6 模型（`ExplorationBlueprint/BlueprintVersion/Mission/Run/Node/Step`）与 `Org` 6 个反向关系字段；未改任何既有 `Crawl*` 模型。
  - `packages/db/prisma/migrations/20261129000000_add_exploration_v2/migration.sql`：6 表 MySQL 8 DDL + 6 个 `orgId` 外键 `ON DELETE CASCADE`。
  - `apps/api-go/internal/exploration/domain/`：`types.go`、`config.go`、`contracts.go`、`errors.go`、`config_test.go`。
  - `apps/api-go/internal/exploration/store/`：`store.go`、`mission_store.go`、`blueprint_store.go`、`run_store.go`、`node_store.go`、`step_store.go`、`store_test.go`。
- 排除项：未触碰 `apps/api-go/internal/crawl*`、`cmd/api/*`、`internal/httproute/*`、`apps/web/**`；未改任何旧后端接线；未新增迁移外的 schema 变更。
- 剩余问题：
  - 本机遵守禁令未运行 `go build`/`go test`/`go vet`/`pnpm test`/Docker/服务，运行证据以普通 CI 精确 head 为准；
  - DDL 未在真实 MySQL 执行（本机禁止迁移），需后续环境以 `pnpm db:migrate` 落地验证；
  - Wave 2 需按 `domain/contracts.go` 锁定接口实现（`Store`、`Fetcher`、`Planner`、`MemoryLearner`、`DeliveryBridge`、`QueueProducer`、`EventPublisher`）。
