# EXPLORE-CORE-001 · V2 Prisma Schema、强类型领域契约与原子 MySQL 存储层

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-CORE-001.prompt.md)

## 任务记录

- 状态：`merged`；[#190](https://github.com/wei500L/newwei/pull/190) → merge `d320b9a5d15f7f6b500e7fefb382fd0323fced40`（2026-12-01）；最终分支 head `217dc2150166` 普通 CI [46317969380](https://github.com/wei500L/newwei/actions/runs/46317969380) 4 主 job 全 success（2 regen skipped 不算通过）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 1A（与 `EXPLORE-PREFILTER-001` 并行，零文件冲突）。
- 前置：无。
- 分支：`codex/explore-core`；worktree：`/Users/oo/project/newwei-explore-core`。
- 独占范围：`packages/db/prisma/schema.prisma`（仅追加 V2 模型与枚举）、`packages/db/prisma/migrations/*_add_exploration_v2/*`、`apps/api-go/internal/exploration/{domain,store}/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-core`；[PR #190](https://github.com/wei500L/newwei/pull/190)（Ready，非 draft）；worktree `/Users/oo/project/newwei-explore-core`。
- 最终 head SHA（代码）：`5a7743306be4a09e529d8e48a17839ab1804f6a3`（其后本交付记录为纯文档提交）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run `46316517960`，`conclusion=success`，`headSha=5a7743306be4a09e529d8e48a17839ab1804f6a3`；`verify`、`vector-integration`、`api-go-user-settings-integration`、`globe-vendor` 均 success；`contract-baseline-regen`、`go-modules-regen` 为 skipped（不计通过）。首次 run `46311245854` 因序号单测 fake 返回值差 1 失败，已修复（`4c01836a`）后重跑通过。
- 复审收口（3 项，已随 `5a774330` 修复并通过 CI）：
  - `domain.Store` 新增并导出 `GetNode(ctx, orgID, id)`，`store/node_store.go` 导出实现供 DeliveryBridge 手动补录复用；
  - `UpsertNodes` 的 `ON DUPLICATE KEY UPDATE` 仅在既有 `status='queued'` 时刷新 `kind/title/priorityScore/freshnessScore/updatedAt`，避免回写覆盖已完成/失败节点；
  - `TransitionRunStatus` 进入 `planning`/`exploring` 时补 `startedAt = COALESCE(startedAt, ?)`；`MatchBlueprintForHost` 增加 `*.parent-host` 通配二级回退匹配，均带单测。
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
