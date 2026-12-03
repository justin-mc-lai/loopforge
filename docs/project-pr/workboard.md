# Project PR Workboard

## 总目标

按项目 PR 流程交付 preset-delivery：`docs/preset-delivery/00-spec/plan.md`。

## 里程碑

- [x] 工作板与 PR 账本建立
- [x] PR01-PR03 基础层（node kind / 仓库 SOP / 员工唯一工作流）
- [x] PR04-PR07 契约与门禁（组合目录 / 预检 / 风险门 / verify scorecard）
- [x] PR08-PR15 已合入本地 main
- [x] PR16 E2E/运维文档骨架 + fixture 对齐真实契约
- [x] PR01-PR16 fast-forward 合入 main（`25b00e2`），PR 栈关闭
- [x] PR16 live 场景（API/seed 级）
- [x] pstack + OpenSpec 默认安装；真实模型低风险链与高风险 migration 样例通过
- [ ] PR17-PR27（本轮不在范围）

## PR 执行账本

| PR | 主题 | Branch / Worktree | 状态 | 测试证据 | 备注 |
|---|---|---|---|---|---|
| PR01 | 统一类型与 node kind | `feat/p01-node-kinds` / `loopforge-wt/preset-p01` | merged_main · #27 closed | `go test ./internal/flow` 6 pass | commit `e775676`；PR #27；`internal/flow` + `domain.NodeKind` |
| PR02 | 仓库级 SOP | `feat/p02-repo-sop`（stacked on PR01） | merged_main · #29 closed | `go test ./internal/repo -run TestRepositorySOP` 2 pass | commit `8ed33fd`；PR #29；唯一绑定、删除保护、HTTP 409 |
| PR03 | AI 员工唯一工作流 | `feat/p03-employee-binding`（stacked） | merged_main · #28 closed | `go test ./internal/repo -run TestAgentWorkflow` 2 pass；catalog/agent HTTP pass | commit `410190e`；PR #28；唯一绑定、skill 存在性、克隆解绑、删除保护 |
| PR04 | preset-combo registry | `feat/p04-preset-registry`（stacked） | merged_main · #30 closed | `go test ./internal/preset -run TestPresetRegistry` 6 pass；HTTP 2 pass；e2e route coverage 覆盖 3 个新路由 | commit `d91f953`；PR #30；8 个只读组合、`GET /api/preset-combos` |
| PR05 | preflight 预检 | `feat/p05-preset-preflight`（stacked） | merged_main · #31 closed | `go test ./internal/preset -run TestPreflight` 6 pass；HTTP pass | commit `a6f1175`；PR #31；十项 key、四状态、`POST /api/preset-combos/preflight` |
| PR06 | risk signals & gates | `feat/p06-risk-gates`（stacked） | merged_main · #32 closed | `go test ./internal/preset -run TestRisk` 6 pass；`go test ./internal/engine -run TestApplyRiskSignalGates` 4 pass | commit `9d0721a`；PR #32；四信号四专用门、unknown fail closed；`engine.applyRiskSignalGates` 只执行声明信号 |
| PR07 | verify matrix & scorecard | `feat/p07-verify-scorecard`（stacked） | merged_main · #33 closed | `go test ./internal/preset -run TestVerify` 6 pass | commit `41f0c98`；PR #33；BlockMerge + GovernanceGate |
| PR08 | capability package | `feat/p08-capability-package` | merged_main | 相关 domain/repo/httpapi/runtime 测试 | 远端 PR #17 已 merged |
| PR09 | OpenSpec 绑定 | `feat/p09-openspec-binding` | merged_main | domain/runtime/engine + e2e unit | 远端 PR #21 已关闭；本地 main 已合并 |
| PR10 | preset release | `feat/p10-preset-release` | merged_main | domain/repo/cmd + docs | 远端 PR #22 已关闭；本地 main 已合并 |
| PR11 | OpenCode 2 runtime | `feat/p11-opencode2-runtime` | merged_main | managedcli/runner + live sandbox 记录 | 远端 PR #20 已关闭；本地 main 已合并 |
| PR12 | preflight evaluator | `feat/p12-preflight` | merged_main | runtime/httpapi preflight tests | 远端 PR #23 已关闭；本地 main 已合并 |
| PR13 | 三种组合/六角色 | `feat/p13-preset-sops` | merged_main | domain/engine/repo tests + seed | 远端 PR #24 已关闭；本地 main 已合并 |
| PR14 | 高风险专项门 | `feat/p14-high-risk-gates` | merged_main | engine tests + seed | 远端 PR #25 已关闭；本地 main 已合并 |
| PR15 | 前端预置/预检 | `feat/p15-frontend` | merged_main | web node tests | 远端 PR #26 已关闭；本地 main 已合并 |
| PR16 | E2E/运维文档 | `fix/p16-preset-evidence`（stacked on PR07 + main） | merged_main · #34 closed | `node --test e2e/unit/preset-*.test.mjs` 21 pass；gated live 7 pass | commits `5b28773`..`e2776e0`；验证矩阵 `docs/testing/preset-delivery-verification.md`；PR #34；修正 fixture 为 small/complex/high_risk、四风险信号、十项预检；plan/workboard 同步 |

## 集成状态

- main：`8abbcd37`，已含 PR01-PR16 与 pstack/OpenSpec 默认安装。部署镜像 `loopforge-platform:local` 来自该提交，platform 容器 healthy，入口 `http://127.0.0.1:8090`。
- 已修正：合并 PR13 产生的 `domain.Issue.RepositoryIDs` 重复声明，`go build ./...` 通过。
- 已验证：PR01-PR07 栈顶（`feat/p07-verify-scorecard`）上 `go test ./internal/flow ./internal/preset ./internal/domain ./internal/repo` 全绿；`go test ./internal/httpapi` 仅剩两个基线环境失败（`TestInstallCLIPutsOpenCodeOnTheConversationPath`、`TestBrowserStreamPushesFramesAndRunsCommands`），在本地 main 上同样失败。
- 已验证：`node --test e2e/unit/preset-*.test.mjs` 21 pass。
- 已验证 live：8 个组合、十项预检、seed 003/004、仓库 SOP/员工绑定 409、preset release v2 pstack integrity OK；低风险真实模型 6 节点全 succeeded；高风险 migration 样例仅跑 risk-migration + rollback 人工门，全节点 succeeded。
- 未验证：真实 GitHub MR（本次无仓库）、OpenSpec 真实 change 失效/重确认、旧实例升级/回退演练、浏览器走查。

## Post-PR16：pstack + OpenSpec 默认安装

- 分支：`feat/pstack-openspec-default`（`e152ed1`）。
- 镜像：OpenSpec 2.2.0、OpenCode 2.4.3、pstack v2（667 文件，upstream `b9ad502`）。
- 安装器导入 v2；seed 003/004 六个共享角色使用 `opencode` 并绑定 `pstack@1`。
- 运行时 materialize pstack 并加载 `opencode/index.js`；运行日志已确认插件加载。
- 低风险真实模型运行 `run-1796271328867818686`：6 节点全部 succeeded，accept 已批准。
- OpenSpec 低风险运行 `run-1796272996499971883`：真实创建 `add-hello` change，`openspec validate --strict` 通过；6 节点全部 succeeded。
- 高风险 migration 样例 `run-1796271624449176825`：仅 `risk-migration` 门执行，rollback 人工门通过，accept 已批准。
- 证据：`docs/testing/preset-delivery-verification.md`。

## 已决策 / 仍开放

1. **规格基线**：用户已接受重建版 `docs/preset-delivery/00-spec/plan.md`。
2. **命名与信号**：按重建版执行 small/complex/high_risk 与 permission/migration/concurrency/budget；原 fixture 的 lite/standard/full 口径未采用。
3. **合并**：PR01-PR16 以 fast-forward 合入 main `25b00e2`，pstack/OpenSpec 默认安装随后合入 `8abbcd37`；PR #27-#34 已关闭，PR #20 已关闭，PR #21-#26 已随 main 关闭。
4. **部署**：本机 Compose `./start.sh dev` 部署成功；preset release v1 已显式导入，integrity `OK`。
5. **仍开放**：真实 GitHub MR、OpenSpec live 失效/重确认、旧实例升级/回退演练、浏览器走查；需要 staging/远端仓库环境。

## 复现命令

```bash
# main（PR01-PR16）
cd /Users/hainagou-laikunqi/Developer/personal/LoopForge
go build ./...
go test ./internal/flow ./internal/preset ./internal/domain ./internal/repo
go test ./internal/httpapi   # 预期仅两个基线环境失败

# PR16 fixtures
node --test e2e/unit/preset-delivery-chain.test.mjs \
  e2e/unit/openspec-change-hash.test.mjs \
  e2e/unit/preset-risk-gates.test.mjs \
  e2e/unit/preset-precheck.test.mjs
```
