# EXPLORE-PREFILTER-001 · URL 规范化、DOM 链接簇摘要与中英双语启发式预筛

返回[重构总架构](../EXPLORATION-V2-ARCHITECTURE.md) · [EXPLORE 纪律](EXPLORE-COMMON.md) · [执行提示词](EXPLORE-PREFILTER-001.prompt.md)

## 任务记录

- 状态：`pr_open`（已在独立 worktree 实现，Ready PR 待评审）。
- 规划基线：`origin/main = 5a0819e6794a9aac0a542effa5ca71840a68bf38`；规划时间：2026-11-29。
- 波次：Wave 1B（与 `EXPLORE-CORE-001` 并行，零文件冲突）。
- 前置：无。
- 分支：`codex/explore-prefilter`；worktree：`/Users/oo/project/newwei-explore-prefilter`。
- 独占范围：`apps/api-go/internal/exploration/extract/**`。
- 验证口径：静态自查 + 回归单测 + 普通 CI 精确 head；本机禁止 `go build`/`go test`；不部署。

## 交付记录（编码窗口填写）

- 分支 / PR / Ready：`codex/explore-prefilter` / [#189](https://github.com/wei500L/newwei/pull/189) / 是（Ready）。
- 最终 head SHA（已由普通 CI 验证的代码+单测提交）：`6924508054cd1ab803694343f9aec9ae551e5fd4`（本行所属仅为 docs-only 回填提交，不改代码）。
- 普通 CI run 与结论（`gh run view --json conclusion,headSha,jobs`）：run `46311004709`，`headSha=6924508054cd1ab803694343f9aec9ae551e5fd4`，`conclusion=success`；jobs：`verify` success、`vector-integration` success、`api-go-user-settings-integration` success、`globe-vendor` success；`go-modules-regen` / `contract-baseline-regen` skipped（regen 通道，不计通过）。
- 实际范围 / 排除项：仅新增 `apps/api-go/internal/exploration/extract/**`（`urlcanon.go`、`scope.go`、`freshness.go`、`classifier.go`、`challenge.go`、`digest.go`、`extract_test.go`）；真机 `go build`/`go test`/`go vet`/Docker/服务一律未运行（遵循本机禁令），`gofmt` 已通过；未连接任何真实服务或数据库。
- 剩余问题：无。Wave 2 的 `engine`/`planner` 消费本包导出的 `CanonicalizeURL` / `CheckScope` / `BuildPageDigest` / `PageStructuralDigest`。
