# Project PR Workboard

## 总目标

按项目 PR 流程交付 preset-delivery：`docs/preset-delivery/00-spec/plan.md`。

## 里程碑

- [x] 工作板与 PR 账本建立
- [x] PR01-PR03 基础层（node kind / 仓库 SOP / 员工唯一工作流）
- [x] PR04-PR07 契约与门禁（组合目录 / 预检 / 风险门 / verify scorecard）
- [x] PR08-PR15 已合入本地 main
- [x] PR16 E2E/运维文档骨架 + fixture 对齐真实契约
- [ ] PR01-PR16 栈式 PR review/merge（需用户确认顺序与 base 策略）
- [ ] PR16 live 场景（需部署后开 `AGENTFLOW_E2E_PRESET_READY=1`）
- [ ] PR17-PR27（本轮不在范围）

## PR 执行账本

| PR | 主题 | Branch / Worktree | 状态 | 测试证据 | 备注 |
|---|---|---|---|---|---|
| PR01 | 统一类型与 node kind | `feat/p01-node-kinds` / `loopforge-wt/preset-p01` | ready_for_review · #27 | `go test ./internal/flow` 6 pass | commit `e775676`；PR #27；`internal/flow` + `domain.NodeKind` |
| PR02 | 仓库级 SOP | `feat/p02-repo-sop`（stacked on PR01） | ready_for_review · #29 | `go test ./internal/repo -run TestRepositorySOP` 2 pass | commit `8ed33fd`；PR #29；唯一绑定、删除保护、HTTP 409 |
| PR03 | AI 员工唯一工作流 | `feat/p03-employee-binding`（stacked） | ready_for_review · #28 | `go test ./internal/repo -run TestAgentWorkflow` 2 pass；catalog/agent HTTP pass | commit `410190e`；PR #28；唯一绑定、skill 存在性、克隆解绑、删除保护 |
| PR04 | preset-combo registry | `feat/p04-preset-registry`（stacked） | ready_for_review · #30 | `go test ./internal/preset -run TestPresetRegistry` 6 pass；HTTP 2 pass；e2e route coverage 覆盖 3 个新路由 | commit `d91f953`；PR #30；8 个只读组合、`GET /api/preset-combos` |
| PR05 | preflight 预检 | `feat/p05-preset-preflight`（stacked） | ready_for_review · #31 | `go test ./internal/preset -run TestPreflight` 6 pass；HTTP pass | commit `a6f1175`；PR #31；十项 key、四状态、`POST /api/preset-combos/preflight` |
| PR06 | risk signals & gates | `feat/p06-risk-gates`（stacked） | ready_for_review · #32 | `go test ./internal/preset -run TestRisk` 6 pass；`go test ./internal/engine -run TestApplyRiskSignalGates` 4 pass | commit `9d0721a`；PR #32；四信号四专用门、unknown fail closed；`engine.applyRiskSignalGates` 只执行声明信号 |
| PR07 | verify matrix & scorecard | `feat/p07-verify-scorecard`（stacked） | ready_for_review · #33 | `go test ./internal/preset -run TestVerify` 6 pass | commit `41f0c98`；PR #33；BlockMerge + GovernanceGate |
| PR08 | capability package | `feat/p08-capability-package` | merged_local | 相关 domain/repo/httpapi/runtime 测试 | 远端 PR #17 已 merged |
| PR09 | OpenSpec 绑定 | `feat/p09-openspec-binding` | merged_local | domain/runtime/engine + e2e unit | 远端 PR #21 open；本地 main 已合并 |
| PR10 | preset release | `feat/p10-preset-release` | merged_local | domain/repo/cmd + docs | 远端 PR #22 open；本地 main 已合并 |
| PR11 | OpenCode 2 runtime | `feat/p11-opencode2-runtime` | merged_local | managedcli/runner + live sandbox 记录 | 远端 PR #20 open；本地 main 已合并 |
| PR12 | preflight evaluator | `feat/p12-preflight` | merged_local | runtime/httpapi preflight tests | 远端 PR #23 open；本地 main 已合并 |
| PR13 | 三种组合/六角色 | `feat/p13-preset-sops` | merged_local | domain/engine/repo tests + seed | 远端 PR #24 open；本地 main 已合并 |
| PR14 | 高风险专项门 | `feat/p14-high-risk-gates` | merged_local | engine tests + seed | 远端 PR #25 open；本地 main 已合并 |
| PR15 | 前端预置/预检 | `feat/p15-frontend` | merged_local | web node tests | 远端 PR #26 open；本地 main 已合并 |
| PR16 | E2E/运维文档 | `fix/p16-preset-evidence`（stacked on PR07 + main） | ready_for_review · #34 | `node --test e2e/unit/preset-*.test.mjs` 21 pass；live gate 未开 | commits `5b28773`..`e2776e0`；验证矩阵 `docs/testing/preset-delivery-verification.md`；PR #34；修正 fixture 为 small/complex/high_risk、四风险信号、十项预检；plan/workboard 同步 |

## 集成状态

- base：本地 `main` 已含 PR08-PR16 的合并提交；PR01-PR07 栈式分支基于 `integration/preset-delivery-base`（`fdac08b`，含编译修复与基础路由 e2e 覆盖）。
- 已修正：合并 PR13 产生的 `domain.Issue.RepositoryIDs` 重复声明，`go build ./...` 通过。
- 已验证：PR01-PR07 栈顶（`feat/p07-verify-scorecard`）上 `go test ./internal/flow ./internal/preset ./internal/domain ./internal/repo` 全绿；`go test ./internal/httpapi` 仅剩两个基线环境失败（`TestInstallCLIPutsOpenCodeOnTheConversationPath`、`TestBrowserStreamPushesFramesAndRunsCommands`），在本地 main 上同样失败。
- 已验证：`node --test e2e/unit/preset-*.test.mjs` 21 pass。
- 未验证：PR16 live 场景；PR09-PR15 的真实部署；PR01-PR07 的浏览器走查。
- 风险：PR01-PR07 为栈式分支，review 需按顺序；若直接对 main 开 PR，diff 会包含前序 PR。

## 需要用户决策 / 阻塞

1. **原始规格缺失（阻塞语义确认）**：`docs/preset-delivery/00-spec/plan.md` 在工作区不存在，也无 git 对象可恢复。当前 plan 为重建版，已记录来源；请确认是否接受为后续基线。
2. **PR01-PR07 合并顺序与 base 策略**：当前为栈式（每个 PR base 为前一个）；建议按 PR01→PR07 review/merge。若要求每个 PR 直接基于 main，需要重新 rebase 并解决依赖。
3. **PR13/PR14 命名与原始 fixture 的差异**：已合入实现使用 small/complex/high_risk 与 permission/migration/concurrency/budget；原始 PR16 fixture 曾使用 lite/standard/full 与 production_write/public_write/data_loss/credentials。本轮选择以已合入实现为准并更新 fixture。若丢失的 plan.md 明确要求前者，需要改回实现并重跑 PR13/PR14/PR16。
4. **PR09-PR15 部署时机**：PR16 live gate 需要部署后设置 `AGENTFLOW_E2E_PRESET_READY=1`；本轮不执行 live。
5. **PR08-PR16 远端 PR 状态**：远端 PR #20-#26 仍为 open，但本地 main 已合并其分支；是否关闭远端 PR、以本地合并为准，或重新推送本地 main，需要决定。
6. **PR16 live 证据**：干净 Linux 沙箱、升级/回退演练需要真实部署；本轮只交付 gated skeleton 与 dry-run 证据。

## 复现命令

```bash
# PR01-PR07 栈顶
cd /Users/hainagou-laikunqi/Developer/personal/loopforge-wt/preset-p01
go build ./...
go test ./internal/flow ./internal/preset ./internal/domain ./internal/repo
go test ./internal/httpapi   # 预期仅两个基线环境失败

# PR16 fixtures
node --test e2e/unit/preset-delivery-chain.test.mjs \
  e2e/unit/openspec-change-hash.test.mjs \
  e2e/unit/preset-risk-gates.test.mjs \
  e2e/unit/preset-precheck.test.mjs
```
