# EXPLORE-DELIVERY-001 · 正文质量门控、itemsingest 流水线直通桥与 NewsSource 适配

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-DELIVERY-001.prompt.md)

## 任务记录

- 状态：`merged`；[#193](https://github.com/wei500L/newwei/pull/193) → merge `45586e98e825f264e77cf7539662a0ae20affaee`（2026-12-01）；最终分支 head `e81a4f61cb9a` 普通 CI [46720522604](https://github.com/wei500L/newwei/actions/runs/46720522604) 4 主 job 全 success（2 regen skipped 不算通过）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 2C（与 `EXPLORE-PLANNER-001`、`EXPLORE-ENGINE-001`、`EXPLORE-QUEUE-001` 4 路并行，零文件冲突）。
- 前置：`EXPLORE-CORE-001`。
- 分支：`codex/explore-delivery`；worktree：`/Users/oo/project/newwei-explore-delivery`。
- 独占范围：`apps/api-go/internal/exploration/delivery/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-delivery`；[PR #193](https://github.com/wei500L/newwei/pull/193)（Ready，非 draft）；worktree `/Users/oo/project/newwei-explore-delivery`。
- 最终 head SHA（代码）：`a4678281493f8a483ecd5bb4f82d6a8b0475ff7b`（其后本交付记录为纯文档提交）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run `46718417162`，`conclusion=success`，`headSha=a4678281493f8a483ecd5bb4f82d6a8b0475ff7b`；`verify`（含 `Lint`、`Typecheck`、`Go tests (api-go gateway + vector-go)`、`Build`）、`vector-integration`、`api-go-user-settings-integration`、`globe-vendor` 均 success；`contract-baseline-regen`、`go-modules-regen` 为 skipped（不计通过）。
- 实际范围 / 排除项：
  - 仅新增 `apps/api-go/internal/exploration/delivery/quality.go`、`bridge.go`、`source_adapter.go`、`delivery_test.go`。
  - 未触碰 `apps/api-go/internal/itemsingest/*`、`apps/api-go/internal/newssourcescheduler/*`、`apps/api-go/internal/crawlfrontier*`、`cmd/api/*`、`internal/httproute/*`、`apps/web/**`。
- 剩余问题：
  - 本机遵守禁令未运行 `go build`/`go test`/`go vet`/`pnpm test`/Docker/服务，运行证据以普通 CI 精确 head 为准；未连接真实 MySQL/Mongo/LiteLLM/Crawl4AI，未部署。
  - Wave 3A/4 需把 `ItemsIngestBridge`、`NewsSourceTriggerAdapter` 接入 `cmd/api`/`internal/httproute`/`newssourcescheduler`，并替换旧 `CompileNewsSourceOverlay`。`ItemExistenceChecker` 为可选快路径（`itemsingest.Service` 未实现时，Create 仍按确定性 ExternalID 幂等去重）。
