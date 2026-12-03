# Preset delivery 实施规格（PR01-PR16）

状态：重建版，待用户确认。
来源：原始 `docs/preset-delivery/00-spec/plan.md` 在当前工作区不存在；本文件依据
`docs/project-pr/workboard.md`、`docs/proposals/issue-18-preset-delivery-sop.md`、
已合入的 PR08-PR16 分支、`internal/domain`/`internal/engine` 现有契约，以及
`e2e/unit/preset-*.test.mjs` 的幸存契约重建。缺失原始规格这一事实已记入
workboard 的“需要用户决策/阻塞”。

## 总目标

新装的 LoopForge 开箱即有三种交付组合、六个共享角色、OpenSpec 唯一规格来源、
执行前检查、高风险专项门与回退门；合并与发布永远由人批准。预置资产
insert-only，升级不覆盖用户副本，回退只关入口、不删规格与证据。

验收谓词：

- 干净安装可见三种组合、六个角色、预置资产，且引用无缺失。
- 同一需求可绑定 OpenSpec change；改一行规格后旧确认失效。
- 执行前检查逐项显示，缺证据为 `unverified`，不得显示为 `supported`。
- 高风险只跑命中的专项；预算耗尽转人工；不可逆变更不得声明可回退。
- 评审与实现至少 agent/executor/model 一项不同，否则启动被拒绝。
- 人工合并不可被 Agent 伪造；PR16 的 live 场景在部署就绪前保持 gated。

## 顺序与依赖

```
PR01 统一 node kind / flow
  └─ PR02 仓库级 SOP
       └─ PR03 AI 员工唯一工作流
            └─ PR04 preset combo registry
                 └─ PR05 preflight
                      └─ PR06 risk signals & gates
                           └─ PR07 verify scorecard
PR08 capability package ─┐
PR09 OpenSpec binding ───┤
PR10 preset release ─────┤
PR11 OpenCode 2 runtime ─┼─> PR12 preflight evaluator
PR13 preset templates ───┤      └─> PR15 frontend
PR14 high-risk gates ────┘
PR16 E2E / 运维 / 升级回退演练（依赖全部）
```

PR01-PR07 是本轮补齐的基础层，按栈式分支交付（每个 PR 独立 commit/branch，
base 为前一个 PR）。PR08-PR16 已由既有分支合入本地 main；PR16 本轮修正
fixture 与文档，使其与 PR13/PR14 的真实契约一致。合并顺序与栈式 PR 的 base
策略需要用户确认。

## PR01 — 统一类型与 node kind

- [x] 依赖：无
- [x] 文件：`internal/domain/node_kind.go`、`internal/flow/flow.go`、`internal/flow/flow_test.go`
- [x] 变更：新增 `NodeKind` 封闭词汇（agent/script/approval/sop/governance/loop）；`internal/flow` 提供 `Normalize`、`Topo`、`Validate`、`ValidateLoopBodyAllowsGovernance`、`ToWorkflow`；未知 kind、未知 stage、环、不可达节点、非独立评审、回退的 `MetricStage` 全部 fail closed。
- [x] 结果：预置模板与存量 workflow 共用一套节点词汇；loop body 允许 governance/approval 节点。
- [x] 验证 unit：`go test ./internal/flow`（6 个测试）。
- [ ] 验证 live：n/a — 纯类型与图校验。
- [ ] 验证 perf：n/a — 无新增热路径。

## PR02 — 仓库级 SOP

- [x] 依赖：PR01
- [x] 文件：`internal/domain/project.go`、`internal/repo/repository_sop.go`、`internal/repo/repository_sop_test.go`、`internal/repo/catalog.go`、`internal/httpapi/catalog.go`
- [x] 变更：`Repository.SOPWorkflowID` 绑定一个仓库默认 LOOP；工作流必须存在且同项目或 shared/generic；同一 workflow 只能属于一个仓库（409）；绑定中的 workflow 禁删（409）。
- [x] 结果：仓库可以声明自己的默认 SOP，删除入口受保护。
- [x] 验证 unit：`go test ./internal/repo -run TestRepositorySOP`（2 个测试）。
- [ ] 验证 live：HTTP 409 映射由 handler 覆盖，未做浏览器走查。
- [ ] 验证 perf：n/a — 绑定只在保存/删除时读列表。

## PR03 — AI 员工唯一工作流

- [x] 依赖：PR02
- [x] 文件：`internal/domain/agent.go`、`internal/repo/agent_workflow.go`、`internal/repo/agent_workflow_test.go`、`internal/repo/catalog.go`、`internal/httpapi/catalog.go`
- [x] 变更：`AgentDefinition.WorkflowID` 把 AI 员工绑定到唯一 LOOP；同 workflow 只能绑定一个员工（409）；跨项目/缺失 workflow 拒绝；绑定员工的 skills 必须存在；克隆员工清空绑定；绑定中的 workflow 禁删（409）。
- [x] 结果：AI 员工与交付链路一一对应，错误在保存/删除时暴露。
- [x] 验证 unit：`go test ./internal/repo -run TestAgentWorkflow`（2 个测试）；`go test ./internal/httpapi -run 'TestCatalog|TestAgent'` 通过。
- [ ] 验证 live：n/a — 规则在 repo 层统一执行。
- [ ] 验证 perf：n/a。

## PR04 — preset combo registry

- [x] 依赖：PR03
- [x] 文件：`internal/preset/registry.go`、`internal/preset/registry_test.go`、`internal/httpapi/preset_combos.go`、`internal/httpapi/preset_combos_test.go`、`internal/httpapi/server.go`
- [x] 变更：八个只读组合（3 个标准 tier + 5 个 lane 变体），每个固定 `sops-v1@1`、`DeliveryTier`、6/9/11 节点和独立评审；`GET /api/preset-combos`、`GET /api/preset-combos/:id`。
- [x] 结果：组合目录可读、不可原地编辑；未知 id 404。
- [x] 验证 unit：`go test ./internal/preset -run TestPresetRegistry`；HTTP 测试覆盖 8 项与 404。
- [ ] 验证 live：n/a — 只读注册表。
- [ ] 验证 perf：n/a — 静态内存表。

## PR05 — preflight 预检

- [x] 依赖：PR04
- [x] 文件：`internal/preset/preflight.go`、`internal/preset/preflight_test.go`、`internal/httpapi/preset_combos.go`
- [x] 变更：`EvaluatePreflight` 固定十项 key 顺序；缺证据/未知状态为 `unverified`，`unsupported` 输入别名映射 `blocked`；`needs_approval` 需要显式 `approvals`；`POST /api/preset-combos/preflight` 返回 `items/blockers/ready`。
- [x] 结果：预检不会把未知能力显示成已支持；阻塞原因逐项可见。
- [x] 验证 unit：`go test ./internal/preset -run TestPreflight`（6 个测试）+ HTTP 测试。
- [ ] 验证 live：真实宿主证据由 PR12 的 `runtime.Evaluate` 注入；本轮只验证契约。
- [ ] 验证 perf：n/a — 纯函数。

## PR06 — risk signals & gates

- [x] 依赖：PR05
- [x] 文件：`internal/preset/risk.go`、`internal/preset/risk_test.go`、`internal/engine/risk_wiring.go`、`internal/engine/risk_wiring_test.go`
- [x] 变更：四信号 `permission/migration/concurrency/budget` 映射四个专用门；未知信号 fail closed；重复去重；`budget` 失败转人工；非空信号集追加回退门；不可逆只生成 `risk-irreversible-confirm` 人工门。引擎在解析角色时只保留声明信号的专项门，并补齐缺失的声明门；未声明信号的门不会执行。
- [x] 结果：高风险只跑命中项，不用无关检查凑数。
- [x] 验证 unit：`go test ./internal/preset -run TestRisk`（6 个测试）。
- [ ] 验证 live：门禁执行路径由 PR14 的 `engine.SelectVerificationGates` 覆盖。
- [ ] 验证 perf：n/a。

## PR07 — verify matrix & scorecard

- [x] 依赖：PR06
- [x] 文件：`internal/preset/verify.go`、`internal/preset/verify_test.go`
- [x] 变更：`EvaluateVerify` 汇总 pass/fail/unverified；代码 head、规格哈希、独立评审、人工批准、空矩阵任一不满足即 `BlockMerge`；`GovernanceGate` 返回合并阻断原因。
- [x] 结果：合并入口拿到单一 scorecard，不能只看测试绿。
- [x] 验证 unit：`go test ./internal/preset -run TestVerify`（6 个测试）。
- [ ] 验证 live：n/a — 纯决策函数。
- [ ] 验证 perf：n/a。

## PR08 — capability package

已合入：`internal/domain/capability_package.go`、`internal/repo/capability_packages.go`、
`internal/runtime/capability_package.go`、`internal/engine/capability_pins.go`、
`migrations/051_capability_package.sql`。不可变版本、manifest 哈希、运行期 pin、
严格 materialize。证据：`go test ./internal/domain ./internal/repo ./internal/httpapi ./internal/runtime` 相关用例。

## PR09 — OpenSpec 绑定与失效

已合入：`internal/domain/spec_binding.go`、`internal/repo/issue_spec_bindings.go`、
`internal/runtime/openspec.go`、`internal/engine/spec_guard.go`、`migrations/052_openspec_binding.sql`。
哈希规范为 `path + NUL + sha256(content) + newline` 排序摘要；改规格后旧确认失效；
dispatch 前重算并冻结。证据：`go test ./internal/domain ./internal/runtime ./internal/engine` 相关用例；
`e2e/unit/openspec-change-hash.test.mjs`。

## PR10 — preset release

已合入：`internal/domain/preset_release.go`、`internal/repo/preset_release.go`、
`deploy/presets/v1`、`migrations/053_preset_release.sql`、`agentflow -preset-action status|import`。
`(release, version, manifestHash)` 幂等、insert-only、哈希不符拒绝、能力包上限 1000。
证据：`go test ./internal/domain ./internal/repo ./cmd/...` 相关用例；`docs/presets.md`。

## PR11 — OpenCode 2 固定版本与插件感知配置

已合入：`internal/managedcli/providers.go`、`internal/runtime/agent_cli.go`、
`internal/runtime/provider_agentcli.go`、`internal/runner/cli_update.go`、`Dockerfile`。
固定 2.4.3 + sha256；配置合成保留 plugins/instructions/agents/skills/permission/mcp；
MCP 二次写入不丢字段。证据：`.audit/issue-18-run/state.md` 的 live sandbox 记录；
`go test ./internal/managedcli ./internal/runner`。

## PR12 — preflight evaluator 与宿主能力矩阵

已合入：`internal/domain/preflight.go`、`internal/runtime/preflight.go`、
`internal/httpapi/preflight.go`。十项 key、四状态、未知→unverified；HTTP 与 MCP 共用。
证据：`go test ./internal/runtime -run TestPreflight`、`go test ./internal/httpapi -run TestPreflight`。

## PR13 — 三种交付组合、六个共享角色、评审独立性

已合入：`internal/domain/delivery_tier.go`、`internal/engine/review_independence.go`、
`migrations/seed/003_preset_templates.sql`。三模板 6/9/11 节点、六共享角色、
`independentOf` 启动校验、TierDecision 降级门。证据：
`go test ./internal/domain ./internal/engine ./internal/repo -run 'TestPreset|TestReviewIndependence|TestDeliveryTier'`；
`docs/presets.md`。

## PR14 — 高风险专项门与回退门

已合入：`internal/domain/risk_signal.go`、`internal/engine/high_risk_gates.go`、
`migrations/seed/004_high_risk_template.sql`。四信号四专用门、回退产物/可行性/人工批准、
不可逆确认。证据：`go test ./internal/engine -run TestHighRisk`；`docs/presets.md`。

## PR15 — 前端预置、执行前检查与需求详情

已合入：`web/app/agents.js`、`web/app/sops.js`、`web/app/assets.js`、
`web/app/issue-drawer.js`、`web/app/preflight.js` 及测试。缺失字段只显示占位，不伪造状态。
证据：`node --test web/app/preflight.test.mjs` 等前端单测；`docs/frontend-preset-preflight.md`。

## PR16 — 隔离 E2E、升级与回退演练

- [x] 依赖：PR01-PR15
- [x] 文件：`e2e/unit/preset-*.test.mjs`、`e2e/api/preset-delivery.test.mjs`、`docs/testing/preset-release-drills.md`、`docs/release-readiness.md`、`docs/api/openapi.yaml`
- [x] 变更：四个无部署 fixture 对齐真实契约（small/complex/high_risk、四风险信号、十项预检）；live 场景继续由 `AGENTFLOW_E2E_PRESET_READY=1` gate；升级/回退 dry-run 脚本保留。
- [x] 结果：CI 可在无部署环境验证契约；live 证据待部署。
- [x] 验证 unit：`node --test e2e/unit/*.test.mjs`（21 pass）。
- [ ] 验证 live：需合并部署后开 gate；本轮未执行。
- [ ] 验证 perf：整链路耗时/token 预算待 live 记录。

## 升级与回退

- 预置资产 insert-only；用户副本保留 `upstreamPreset` 与版本，更新走显式“应用更新”，只做三方比较。
- 运行中的 Run 用启动快照：模板、能力包、规格哈希、二进制哈希不随升级变化。
- 回退只关入口：停用新组合、保留用户副本、旧版本资产、OpenSpec 文件、历史运行与证据；不删规格，不用旧 writer 覆盖新数据。
- 数据迁移全部在 `migrations/` 显式执行；新增脚本用未占用序号，执行顺序以发布说明为准。

## 未决问题（需要人决定）

1. 原始 `plan.md` 缺失，本文件是重建版；是否接受它作为后续规格基线。
2. PR01-PR07 采用栈式分支（每个 base 为前一个 PR）；是否按此顺序 review/merge，或改 rebase 到 main。
3. PR09-PR15 何时部署，以开启 PR16 live gate。
4. PR16 live 场景需要在真实部署上执行，本轮只交付 gated skeleton 与 dry-run 证据。
