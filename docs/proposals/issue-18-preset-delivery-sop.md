# Issue #18 落地方案：预置交付组合、OpenSpec 唯一规格来源、OpenCode 2 + pstack 宿主

状态：待评审。本文件只做设计与实施顺序，不含代码。

## 变更内容

新装的 LoopForge 不再从空白开始。安装后即可看到三种交付组合（小改动 / 复杂需求 / 高风险变更）、六个角色模板、OpenSpec 与 pstack 能力资产，以及一份逐项有证据的执行前检查。规格只来自仓库里的 OpenSpec；pstack 只提供工作方法；合并与发布永远由人批准。

## PR 顺序与依赖

| PR | 内容 | 依赖 | 分支来源 | 可触文件 |
| --- | --- | --- | --- | --- |
| PR0 | OpenCode 2 契约实测（spike，无产品代码） | 无 | trunk | `docs/proposals/`、`.audit/` |
| PR09 | OpenSpec 变更绑定、哈希与失效规则 | 无 | trunk | `internal/domain/`、`internal/repo/`、`internal/httpapi/`、`internal/engine/`、`migrations/` |
| PR10 | 预置资产包：版本化 preset release + 显式导入 + 多包绑定 | PR08 已合入 | trunk | `deploy/presets/`、`internal/domain/`、`internal/repo/`、`internal/runtime/`、`cmd/`、`migrations/` |
| PR11 | OpenCode 2 固定版本 + 插件感知的配置合成 | PR0 | trunk | `internal/runtime/`、`internal/managedcli/`、`internal/runner/`、`Dockerfile` |
| PR12 | 执行前检查评估器与宿主能力矩阵 | PR10、PR11 | trunk | `internal/domain/`、`internal/runtime/`、`internal/httpapi/`、`internal/mcp*` |
| PR13 | 三种交付组合 + 六个角色模板 + 评审独立性 | PR09、PR10 | trunk | `migrations/seed/`、`internal/domain/`、`internal/engine/`、`internal/repo/` |
| PR14 | 高风险专项门与回退门 | PR13 | trunk | `internal/domain/`、`internal/engine/`、`migrations/seed/` |
| PR15 | 前端预置、执行前检查与需求详情 | PR12、PR13 | trunk | `web/app/`、`web/`、`docs/api/` |
| PR16 | 隔离 E2E、升级与回退演练、运维文档 | 全部 | trunk | `e2e/`、`scripts/`、`docs/`、`start.sh` |

依赖图：

```
PR0 ──> PR11 ──> PR12 ──┐
PR09 ──┐                 ├──> PR15
PR10 ──┴──> PR13 ──> PR14 ┘
                    └──> PR16 <── PR11/PR12/PR14/PR15
```

PR09、PR10 可并行；PR11 与 PR13 可并行；PR15 必须等检查器和模板都稳定；PR16 最后。每条 PR 都从 trunk 拉分支，不叠分支。

## 现状：已经能复用的机制

| 工单要求 | 现有机制 | 位置 |
| --- | --- | --- |
| 版本化能力资产、完整性、运行期固定 | capability package（manifest、哈希、状态、`RunAssetKindCapabilityPackage`） | `internal/domain/capability_package.go`、`internal/repo/capability_packages.go`、`internal/engine/capability_pins.go` |
| 资产落到工作区 | `MaterializeCapabilityPackage`（严格校验后整树写入） | `internal/runtime/capability_package.go` |
| 预置流程与角色 | `generic_templates`（workflow + agents + rules + skills 一个包） | `internal/repo/generic_store.go`、`migrations/seed/001_public_catalog.sql` |
| 执行前清单 | `WorkflowRequirement`（key/label/hint/setup） | `internal/domain/workflow.go` |
| 人工门与验证门 | `approval` 节点、`VerificationGate`（command/manual/mr） | `internal/domain/workflow.go` |
| 角色指纹与重跑安全 | `RoutingRoleFingerprints` | `internal/engine/workflow_routing.go` |
| 工单来源快照与托管识别 | P01/P02 已合入（#16、#19） | `internal/repo/issue_source_snapshots.go`、`internal/domain/repository_identity.go` |
| Agent CLI 私有 HOME、MCP 注入 | `agentCLIProvider`、`WriteAgentCLIMCPConfig` | `internal/runtime/provider_agentcli.go`、`internal/runtime/agent_cli.go` |
| 阶段归类 | `WorkflowNode.MetricStage`（clarification/development/testing） | `internal/domain/workflow.go` |
| 宿主能力上报 | `Runner.Runtimes`、`RepositoryIdentity`、`CapabilityHostRequirement`（仅声明） | `internal/domain/runner.go`、`internal/domain/repository_identity.go` |

结论：不需要新子系统。需要补四块：规格绑定、风险档、预置版本、宿主适配。

## 缺口与硬约束（实测，不是推测）

1. **pstack 包超过能力包文件上限。** pstack-claude v0.9.161（`b9ad502`）的 `plugins/pstack` 有 667 个文件、6.0 MB，而 `CapabilityPackageMaxFiles = 500`。要么放宽上限并说明内存与耗时代价，要么裁剪包内容。裁剪会破坏 `plugins/pstack` 相对路径，工单明确禁止。
2. **OpenSpec 不是文本资产。** 本机 openspec 2.2.0 是 73 MB 独立二进制（`openspec install <version>` 安装，无 Node 依赖）。能力包只存文本，二进制必须走宿主依赖。
3. **`opencode.json` 现在被整份覆盖。** `WriteAgentCLIMCPConfig` 对 opencode 直接写出 `{$schema, mcp, permission, autoupdate, share}`。后续任何一次 MCP 写入都会抹掉 `plugins`、`instructions`、`agents`。
4. **opencode 没有版本固定。** `cli_ondemand.go` 用 npm 包名 `opencode-ai` 安装，会拿到任意最新版（工单提到的 1.19.6 就是这条路径）。
5. **预置模板无法升级。** seed 用 `INSERT IGNORE`，升级只会跳过已有行；模板里也没有上游版本字段，用户副本无法知道有新版本。
6. **能力包只到“记录”，没到“执行”。** `MaterializeCapabilityPackage` 只在测试里被调用；运行期还没有把包写进工作区并让 CLI 加载。
7. **没有规格模型。** 没有 OpenSpec 变更引用、哈希、确认与失效；只有工单来源快照。
8. **没有风险档。** `SOPLane` 分的是产品/前端/后端/修复，不是风险等级，不能表达“小改动不得用于高风险”。
9. **没有评审独立性约束。** 现有模板里“独立评审”只是一个节点名；引擎不检查它与实现节点是否同一角色、同一执行器、同一模型。
10. **宿主能力检查是散的。** Runner 报运行时、仓库身份报连接器、能力包只声明 `HostRequirements` 但没人探测。执行前检查要把这三处收成一个评估器。
11. **阶段不必新增字段。** 已有 `MetricStage`（澄清/开发/测试），三档组合复用它做阶段归类，只新增风险档与决策记录。

## 目标数据模型

先定形状，后面每个 PR 只填一种形状，不再靠命名约定。

```go
// 风险档：模板自带默认，需求上记录一次人类决定。
type DeliveryTier string // "small" | "complex" | "high_risk"

type TierDecision struct {
    Chosen        DeliveryTier
    Suggested     DeliveryTier
    Reason        string
    RiskSignals   []string   // permission, migration, concurrency, budget, rollback
    DecidedBy     int64
    DecidedAt     time.Time
    OverrideNote  string     // 只有从高风险降级时才必填
}

// 规格绑定：只存引用与哈希，不存正文。
type SpecBinding struct {
    Provider     string            // "openspec"
    RepositoryID string
    ChangeName   string
    ChangePath   string            // openspec/changes/<name>
    BaseCommit   string
    FileHashes   map[string]string // 相对路径 -> sha256
    ChangeHash   string            // 全部文件哈希的规范摘要
    ConfirmedBy  int64
    ConfirmedAt  time.Time
    InvalidatedAt *time.Time
    InvalidReason string
}

// 预置发布：一组包的版本 + 模板 + 角色，insert-only。
type PresetRelease struct {
    ID         string
    Version    int
    Upstream   CapabilityPackageSource
    Packages   []AgentCapabilityPackage
    TemplateIDs []string
    RoleIDs    []string
    CreatedAt  time.Time
}

// 执行前检查：一个评估器的输出，三个入口共用。
type PreflightItem struct {
    Key      string // v2-binary, plugin, skills, agents, route-hook, models, openspec, budget, permission, reviewer
    Status   string // 复用 CapabilityStatus* 四个值
    Reason   string
    Evidence map[string]string
}
```

`SpecBinding` 挂在需求上；`Run` 启动时复制一份并冻结。`PresetRelease` 与 `AgentDefinition.CapabilityPackage` 一起进入现有 run asset pins，所以旧运行不受新版本影响。

## 执行链与阻塞点

```
选择组合
  → 校验 OpenSpec change 存在、validate 通过、AC 已确认（人）
  → 预检：二进制/插件/注册/模型/凭据/预算/reviewer
  → 启动 Run：冻结模板、规格哈希、能力包版本、二进制哈希
  → 节点执行（pstack 在阶段内部选方法）
  → 评审：固定代码 head + 规格哈希，身份/模型与实现不同
  → 人工合并（不可代签）
```

每一步的阻塞条件：

| 步骤 | 阻塞条件 | 结果 |
| --- | --- | --- |
| 选组合 | 范围不清或缺 AC | 进入澄清，不执行 |
| 规格 | change 不存在、validate 失败、哈希为空 | `blocked`，提示缺什么 |
| 预检 | V2 不符、插件未加载、技能/代理/路由未注册、模型未映射、reviewer 缺失 | `blocked`，不回退 V1、不静默继续 |
| 启动 | 绑定的能力包版本不存在 | 拒绝启动（已有行为） |
| 评审 | 规格哈希或代码 head 与确认时不同 | 旧确认与旧 PASS 失效，要求重评 |
| 合并 | 没有人工批准 | 任何 Agent 调用都不能通过 |

## 三种交付组合

| 组合 | 节点链 | 绑定角色 | 额外门 |
| --- | --- | --- | --- |
| 小改动 | spec → implement → test → review → mr → accept | 规格、实现、测试、评审 | OpenSpec validate、独立评审、人工合并 |
| 复杂需求 | explore → design(实验) → spec → 规格确认(approval) → implement → test → review → mr → accept | 全部六个 | 实验产物、规格确认、独立评审、人工合并 |
| 高风险变更 | 复杂链 + 专项验证 → 回退验证 → accept | 全部六个 | 权限/迁移/并发/预算专项（按信号选）、回退报告、回退可行性验证 |

高风险只跑命中的专项，不拿无关检查凑数。降级到小改动必须有 `TierDecision.OverrideNote` 和人工身份，否则拒绝。

## PR 明细

### PR0 — OpenCode 2 契约实测（spike）

- [ ] 依赖：无
- [ ] 文件：`docs/proposals/opencode2-contract-spike.md`、`.audit/opencode2/`
- [ ] 变更：在 Linux 沙箱里实测固定版本 OpenCode 2，记录 `--version`、二进制哈希、`plugins` 数组对目录入口的解析规则、`Plugin.define` 与默认导出是否都接受、技能/代理/路由注册的可观测方式、事件流字段。
- [ ] 结果：一份可执行的适配结论，指出 pstack 的 `opencode/index.js` 需要包装还是可直接加载。
- [ ] 验证 unit：n/a — 纯实测记录
- [ ] 验证 live：沙箱内加载 pstack，断言 `pstack-poteto-mode` 技能与 `pstack:poteto-agent` 代理可见；根会话 context hook 被注入；子会话不重复注入。通过判据：三处都有真实输出，不是文件存在。
- [ ] 验证 perf：冷启动到首事件耗时，记录基线；不设阈值，作为 PR11 的输入。

### PR09 — OpenSpec 规格绑定与失效

- [ ] 依赖：无
- [ ] 文件：`internal/domain/spec_binding.go`、`internal/repo/issue_spec_bindings.go`、`internal/repo/spec_bindings_test.go`、`internal/httpapi/spec_bindings.go`、`internal/engine/spec_guard.go`、`migrations/052_openspec_binding.sql`、`docs/api/openapi.yaml`
- [ ] 变更：新增 `SpecBinding`；从工作区读取 `openspec/changes/<name>`，调 `openspec show <name> --json` 与 `openspec validate <name> --strict`；解析放在边界，内部只用强类型；需求上保存绑定，Run 启动时冻结。
- [ ] 结果：需求详情能看到 change、文件哈希、确认人、失效原因；改一行 spec 后旧确认自动失效。
- [ ] 验证 unit：哈希稳定性（同内容不同顺序同哈希）、缺失 change、validate 失败、失效转换。
- [ ] 验证 live：隔离项目 `openspec init` 建 change，绑定后修改 delta spec，调用确认接口返回 `spec_changed`；再 validate 失败时返回 `blocked` 与具体 finding。
- [ ] 验证 perf：100 个规格文件哈希计算 p95 ≤ 200ms（先测 trunk 基线）；超过即失败。

### PR10 — 预置资产包与显式导入

- [ ] 依赖：PR08（已合入）
- [ ] 文件：`deploy/presets/<release>/manifest.json`、`deploy/presets/` 资产、`internal/domain/preset_release.go`、`internal/repo/preset_releases.go`、`cmd/`（`-preset-action status|import`）、`migrations/053_preset_release.sql`、`scripts/install-schema-extensions.sh`、`start.sh`
- [ ] 变更：`PresetRelease` 记录一组包版本与模板/角色 ID；导入是显式命令，按 `(release, version, manifestHash)` 幂等，insert-only；`AgentDefinition` 支持绑定多个能力包；放宽能力包文件上限到 1000 并补一条说明。
- [ ] 结果：`preset-action status` 显示 pstack/OpenSpec 资产版本与完整性；重复导入不新增行；用户副本不受影响。
- [ ] 验证 unit：导入幂等、版本冲突、哈希不符拒绝、多包绑定 pin 去重。
- [ ] 验证 live：干净库执行一次导入，`capability-packages/<id>/versions/1/integrity` 为 OK；再执行一次，行数不变；删除一个文件后 integrity 失败。
- [ ] 验证 perf：6 MB / 667 文件 materialize p95 ≤ 2s（bench 已存在，先测基线）；超过即失败。

### PR11 — OpenCode 2 固定版本与插件感知配置

- [ ] 依赖：PR0
- [ ] 文件：`internal/managedcli/providers.go`、`internal/runtime/cli_ondemand.go`、`internal/runtime/agent_cli.go`、`internal/runtime/provider_agentcli.go`、`internal/runner/cli_update.go`、`Dockerfile`
- [ ] 变更：新增“固定运行时”概念（版本、sha256、os/arch、来源），与“可更新 CLI”分开；opencode 走固定版本安装并校验哈希；配置合成改成一份完整文档（plugins/instructions/agents/skills/permission/mcp），任何后续写入都保留这些字段。
- [ ] 结果：预置组合在版本不符时 `blocked`，不回落 V1；MCP 重写不再抹掉插件。
- [ ] 验证 unit：配置合成保留 plugins/instructions；版本不符拒绝；哈希不符拒绝；MCP 二次写入不丢字段。
- [ ] 验证 live：沙箱内 `opencode --version` 为固定 2.x，哈希与清单一致；加载 pstack 后技能与代理可见；写一次 MCP 后再查，插件仍在。
- [ ] 验证 perf：配置合成 p95 ≤ 50ms（bench）；超过即失败。

### PR12 — 执行前检查与宿主能力矩阵

- [ ] 依赖：PR10、PR11
- [ ] 文件：`internal/domain/preflight.go`、`internal/runtime/preflight.go`、`internal/httpapi/preflight.go`、`internal/mcp*`、`docs/api/openapi.yaml`
- [ ] 变更：一个评估器输出 `[]PreflightItem`；HTTP、MCP、UI 都调它；每项带状态、原因、证据；未知一律 `unverified`，不默认 `supported`。把现有三处能力来源（`Runner.Runtimes`、`RepositoryIdentity`、`CapabilityHostRequirement`）收进同一个评估器，不再各自判断。
- [ ] 结果：十项检查分别显示，不能合成一个绿色“已安装”。
- [ ] 验证 unit：每项四种状态的判定表；缺证据时为 `unverified`。
- [ ] 验证 live：真实沙箱里逐项触发失败（错误版本、`session hook: off`、技能路径碰撞、无 reviewer、模型未映射），API 与 MCP 返回同一 key 与同一原因。
- [ ] 验证 perf：一次完整预检 p95 ≤ 3s（本机 MySQL + 一次 openspec show）；超过即失败。

### PR13 — 三种组合、六个角色、评审独立性

- [ ] 依赖：PR09、PR10
- [ ] 文件：`migrations/seed/003_preset_templates.sql`、`internal/repo/generic_workflows.go`、`internal/domain/workflow.go`、`internal/domain/agent.go`、`internal/engine/run_start.go`、`internal/engine/review_independence.go`
- [ ] 变更：三条模板 + 六个共享角色（规格、设计、实现、测试、评审、风险）；节点声明 `independentOf`；启动时校验评审角色与实现角色的 agent/executor/model 至少一项不同，并把结论写进 `NodeRun`；模板带 `presetRelease` 与版本；节点用现有 `MetricStage` 标注阶段，不新增 run 级 phase 字段。
- [ ] 结果：新项目不写角色/流程也能分别启动三种组合；同一角色自评被拒绝。
- [ ] 验证 unit：三张图的阶段与产物契约；同角色/同执行器/同模型三种拒绝；降级缺记录拒绝。
- [ ] 验证 live：隔离项目分别启动三条组合，跑到第一个 agent 节点，断言阶段链与角色绑定；把评审角色改成实现角色后启动返回 `blocked`。
- [ ] 验证 perf：n/a — 模板与校验不引入新热路径。

### PR14 — 高风险专项门与回退门

- [ ] 依赖：PR13
- [ ] 文件：`internal/domain/verification.go`、`internal/engine/gates.go`、`migrations/seed/004_high_risk_template.sql`、`docs/`
- [ ] 变更：按 `RiskSignals` 选择专项验证（权限、迁移、并发、预算）；回退门要求 `rollback.md` 产物 + 可行性检查 + 人工批准；不可逆操作不得声明可回退。
- [ ] 结果：高风险样例确实执行对应专项；测试失败不放行；预算耗尽转人工，不重试成成功。
- [ ] 验证 unit：信号到专项的映射；缺回退产物拒绝；不可逆标记拒绝“可回退”结论。
- [ ] 验证 live：迁移类高风险样例跑一遍，故意让回退脚本失败，批准被拒绝并给出原因。
- [ ] 验证 perf：n/a — 复用现有 gate 执行路径。

### PR15 — 前端预置、执行前检查与需求详情

- [ ] 依赖：PR12、PR13
- [ ] 文件：`web/app/agents.js`、`web/app/flows.js`、`web/app/assets*.js`、新增预检与需求详情模块、`web/app/*.css`、`docs/api/`
- [ ] 变更：能力资产页显示来源/版本/只读模板身份；Agent 定义页显示六个角色模板；流程模板页显示三个有说明的组合与风险建议；项目页显示执行前检查；需求详情同时显示来源、OpenSpec change、确认状态、组合、阶段、阻塞原因、证据。
- [ ] 结果：用户只选模型与自己的凭据，不再手拼角色/rules/skills/MCP。
- [ ] 验证 unit：前端状态渲染与 API 字段一致。
- [ ] 验证 live：浏览器走一遍干净安装 → 选组合 → 预检失败 → 补齐 → 启动；通过判据：阻塞原因与 API 返回逐字一致。
- [ ] 验证 perf：n/a — 无新增热路径；页面加载预算沿用现有。

### PR16 — 隔离 E2E、升级与回退演练

- [ ] 依赖：PR09–PR15
- [ ] 文件：`e2e/`、`scripts/`、`docs/deployment.md`、`docs/release-readiness.md`、`start.sh`
- [ ] 变更：干净 Linux 沙箱跑通三种组合各一条低风险样例；升级演练（旧实例 + 新 preset release + 用户副本保留）；回退演练（关闭入口，保留副本与证据）；文档写清运维步骤。
- [ ] 结果：验收标准逐条有证据；升级不覆盖用户资产；回退不删规格。
- [ ] 验证 unit：n/a — 端到端场景
- [ ] 验证 live：三条链路从 OpenSpec change 追到 run、固定 head、测试、独立审查、PR；通过判据：每一步都有可打开的产物或记录。
- [ ] 验证 perf：整条链路耗时与 token 预算记录基线；不设阈值，作为容量规划输入。

## 升级与回退

- 预置资产 insert-only。用户复制模板后保留 `upstreamPreset` 与版本，更新走显式“应用更新”，只做三方比较，不覆盖本地改动。
- 运行中的 Run 用启动时快照：模板、能力包、规格哈希、二进制哈希都不随升级变化。
- 回退只关入口：停用新组合、保留用户副本、旧版本资产、OpenSpec 文件、历史运行与证据。不删规格，不用旧 writer 覆盖新数据。
- 数据迁移全部是 `migrations/` 下的显式 SQL；不加启动时 seed。目录里已有重复序号（两个 `018`、`036`、`037`、`039`、`041`、`042`），新脚本从 `052` 起用未占用的号，执行顺序以发布说明为准，不靠文件名排序。

## 未决问题（需要人决定）

1. 能力包文件上限从 500 放宽到 1000，还是把 pstack 拆成“核心技能包 + 参考包”？前者简单，后者更省内存。倾向前者，PR10 里先测。
2. 六个角色是“共享只读模板”还是“每个模板自带副本”？共享更像产品预置，副本更符合现有克隆语义。倾向共享 + 克隆时复制，PR13 定。
3. OpenSpec 二进制放镜像还是安装时下载？镜像更可控，镜像体积 +73 MB。倾向放镜像。
4. 高风险专项集合第一版只做权限、迁移、并发、预算四项，还是再加媒体/浏览器？倾向四项，其余按真实依赖后续开放。

## 验收映射

| 工单验收 | 覆盖 PR |
| --- | --- |
| 干净安装可见三种 SOP、角色、资产，无缺失引用 | PR10、PR13、PR15 |
| 升级保留用户定制，重复安装不覆盖 | PR10、PR16 |
| 隔离项目绑定后分别启动三种组合 | PR13、PR16 |
| 从 OpenSpec change 追到 run/head/测试/审查/PR | PR09、PR16 |
| 缺 AC/规格/仓库/凭据/reviewer 时 UI/API/MCP 一致阻塞 | PR12、PR15 |
| 规格或 head 变化后旧确认失效 | PR09 |
| 高风险专项与回退验证真实执行 | PR14 |
| 人工合并不可被伪造 | PR13、PR14 |
| pstack 在 Linux 沙箱真实加载并验证引用/委派/权限 | PR0、PR11、PR16 |
| 原有角色/技能/流程与 Git SSH 回归 | PR16 |
