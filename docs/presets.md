# Preset releases

A preset release is a versioned, explicitly imported bundle of capability
package versions. It never edits a user's copied skills, rules, agents or other
catalog assets: importing a release only pins immutable package versions in
the database. Upgrading a preset means publishing a new release version and
importing it; existing user copies stay untouched.

The server does not import presets at startup. The installer runs the explicit
import once, before applying `migrations/seed/*.sql`, so the shipped `v2`
release (pstack) exists before the preset roles bind it. `start.sh pull` copies `deploy/presets/v2` into the running platform before
importing, so an older image without the release still gets the default pstack package.

## Release directory

```
deploy/presets/<release>/
  manifest.json
  manifest.sha256
  packages/...
```

- `manifest.json` declares `release`, `version`, `upstream`, `packages`,
  `templateIds` and `roleIds`.
- Each `packages[]` entry has `packageId`, `version`, `manifestHash`, display
  metadata (`name`, `description`, `license`, `shared`) and a `files[]` list.
- Each `files[]` entry has a clean relative `path` (relative to the release
  directory), its `sha256`, its `size` in bytes and an optional `mode`
  (default `0644`).
- `manifestHash` of a package is the sha256 over the frozen file paths,
  per-file hashes, sizes, modes and executable bits, computed by
  `domain.CapabilityManifestHash`. It is not the hash of a single file.
- `manifest.sha256` contains the sha256 of the exact bytes of `manifest.json`.

`deploy/presets/v1` is the minimal format example: one package
(`preset-core`) with three placeholder files. `deploy/presets/v2` is the
default pstack release: the MIT-licensed pstack plugin at upstream commit
`b9ad502` (667 files, 6.2 MB), pinned as package `pstack` version 1. The
installer imports it and seed 003/004 binds it to the six shared roles; the
roles use OpenCode, the pinned pstack host.

## Commands

Both commands are administrator actions. They read `AGENTFLOW_MYSQL_DSN` (or
`-mysql-dsn`) and exit without starting HTTP or worker services.

```bash
# List imported releases, pinned package versions and byte-level integrity.
agentflow -preset-action status

# Import the shipped v1 release (same name also works as a directory path).
agentflow -preset-action import -preset-release v1

# Import a manifest from an absolute path.
agentflow -preset-action import \
  -preset-release /path/to/deploy/presets/v1/manifest.json
```

`-preset-action status` prints a text table with the release id, release
version, release manifest hash, each pinned package id/version/hash and an
integrity result. `OK` means the stored payload still matches the frozen
manifest; `FAIL(...)` and `MISSING` are reported per package version. Status
never repairs or rewrites a package.

## Import contract

1. Read `manifest.json` and verify it against `manifest.sha256`.
2. Parse and validate the manifest; duplicate package pins collapse into one
   import, while the same pin with two different hashes is rejected.
3. Read every declared file and compare its bytes against the declared
   sha256 and size. A missing or changed file aborts the import.
4. Rebuild the capability package manifest through the same domain validator
   the HTTP import uses and check its hash against the declared
   `manifestHash`.
5. Write all new package versions and the release row in one transaction. A
   failure rolls back every package version written by that import.

An exact `(release, version, manifestHash)` re-import is a no-op. A different
manifest hash for the same release version is rejected: publish a new version
instead. A package version already stored with the same hash is reused; one
with a different hash is rejected because package versions are immutable.

The schema note lives in `migrations/053_preset_release.sql`; the table is
created by gorm's incremental AutoMigrate, and no seed or data migration is
performed in code.

---

# 预设交付组合（PR13）

预设通过 `migrations/seed/003_preset_templates.sql` 显式安装，应用启动不写种子数据。三个模板使用同一发布引用 `presetRelease = sops-v1`、`presetVersion = 1`，并用 `deliveryTier` 声明风险档。所有阶段仍复用 `WorkflowNode.MetricStage`，不新增 run 级 phase 字段。

## 三档组合

| 风险档 | 模板 ID | 节点链 |
|---|---|---|
| `small` | `preset-small-change` | `spec → implement → test → review → mr → accept` |
| `complex` | `preset-complex-requirement` | `explore → design → spec → 规格确认 → implement → test → review → mr → accept` |
| `high_risk` | `preset-high-risk-change` | 复杂链在 `mr` 后增加 `专项验证 → 回退验证 → accept`；两个专项节点是占位，实际门禁由后续 PR 补齐 |

`review` 节点声明 `independentOf: implement`。启动时引擎比较评审与实现节点的 agent ID；相同才继续比较 executor ID 和 model。三者全同则以 `blocked` 拒绝启动。通过的检查结果冻结到对应 `NodeRun.reviewIndependence`，包含被评审节点、实际角色/执行器/模型与差异结论。

## 六个共享角色

三条模板引用同一组 `shared: true` 的角色：`规格`、`设计`、`实现`、`测试`、`评审`、`风险`。默认六个角色都使用 `opencode` 并绑定 `pstack@1`，由 pstack 选择工作方法；评审与实现是不同 agent，满足独立性检查。项目可按需覆盖 executor/model。`explore` 复用设计角色，`mr` 复用实现角色，高风险专项节点复用风险角色。

## 风险档降级门

需求用 `Issue.tierDecision` 记录自己的风险档。由 `high_risk` 降到 `complex` 或 `small` 时，必须同时提供非空 `overrideNote` 和正数 `decidedBy`，否则 `ValidateTierDowngrade` 返回 `blocked` 错误。升级或同档调整不需要覆盖说明。

---

# 高风险专项门与回退门（PR14）

高风险变更通过工作流顶层的 `riskSignals` 声明自己的风险特征。引擎只按命中的信号生成专项验证门，不用无关检查凑数；未声明任何信号时不生成高风险门。

## 风险信号与专项门映射

`internal/domain/risk_signal.go` 定义 `RiskSignal` 类型和四个取值：

| 信号 | 专项门 ID | 执行方式 | 失败策略 |
|---|---|---|---|
| `permission` | `risk-permission` | command，检查 `permission-verify.md` | `fail` |
| `migration` | `risk-migration` | command，检查 `migration-verify.md` | `fail` |
| `concurrency` | `risk-concurrency` | command，检查 `concurrency-verify.md` | `fail` |
| `budget` | `risk-budget` | command，检查 `budget-verify.md` | `human` |

`internal/engine/high_risk_gates.go` 的 `SelectVerificationGates(signals, irreversible)` 完成信号到门的映射：

- 信号先经 `RiskSignals.Validate()` 校验，未知信号直接报错，避免拼写错误静默漏门；重复信号去重，组合声明不会产出重复门。
- 专项门复用现有 `domain.VerificationGate` 的 command 模式与 `internal/engine/gate_*.go` 执行路径，不新增门禁引擎。
- 测试失败不放行：前三个专项门 `onFailure=fail`，验证报告缺少通过标记时命令失败，节点不得通过。
- 预算耗尽转人工：`risk-budget` 的 `onFailure=human`；报告缺少 `BUDGET_OK=true` 时提交 `decision=human`，不做自动重试把它变成 pass。

## 回退门

`SelectVerificationGates` 在非空信号集上追加一组回退门，全部复用 `before_publish` 阶段：

- `risk-rollback-artifact`：command 门，要求 `rollback.md` 产物存在且非空。
- `risk-rollback-feasibility`：command 门，要求 `rollback-feasibility.md` 含 `FEASIBLE=true`。
- `risk-rollback-approval`：manual 门，要求人工批准，`onFailure=human`。

`ValidateRollback(signals, artifacts, rollbackApproved)` 在产物层面复核同一组要求：缺 `rollback.md`、缺可行性证据、可行性未通过、缺人工批准都会返回错误。

### 不可逆变更

声明 `irreversible: true` 的风险项不得给出"可回退"结论：

- `SelectVerificationGates(..., irreversible=true)` 不生成任何 command 模式的回退可行性门，只生成 `risk-irreversible-confirm` 这个 manual 门（`onFailure=human`），由人确认不可逆操作。
- `ValidateRollback` 发现 `rollback.md` 声明不可逆却同时声明可回退时直接拒绝，即使可行性检查和人工批准都通过也不放行。

## 样例 seed

`migrations/seed/004_high_risk_template.sql` 提供一个显式安装的高风险模板 `high-risk-gated-delivery`。它在 workflow 顶层声明四种 `riskSignals`，节点使用现有 `MetricStage`（`clarification`/`development`/`testing`/`none`），并在角色上挂载与 `SelectVerificationGates` 一致的门禁列表。应用启动不写种子数据，脚本使用 `INSERT IGNORE` 保留运维修改。

---

# 预设组合、预检、风险门与验证矩阵（PR04-PR07）

`internal/preset` 是只读契约层，不写数据库。它把交付组合、执行前检查、风险门和验证矩阵放在同一处，REST 与后续 MCP 入口共用。

## 八个只读组合

`internal/preset/registry.go` 固定八个组合：`preset-small-change`（6 节点）、`preset-complex-requirement`（9 节点）、`preset-high-risk-change`（11 节点），以及 frontend/backend/design/repair/migration 五个同构 lane 变体。每个组合都带 `deliveryTier`、`presetRelease=sops-v1`、`presetVersion=1` 和 `readonlyTemplate=true`，采用组合只能复制到项目，不能原地修改。

`GET /api/preset-combos` 返回 `{items:[...]}`，`GET /api/preset-combos/:id` 返回单个组合。未知组合返回 404。

## 十项执行前检查

`POST /api/preset-combos/preflight` 接受 `{comboId, items[], approvals[], config}`。十个 key 的顺序固定为 `pinned-binary`、`plugin`、`skills`、`agents`、`route-hook`、`models`、`openspec`、`credentials`、`budget`、`reviewer`。状态复用能力包四值：`supported`、`needs_approval`、`unverified`、`blocked`（`unsupported` 作为 `blocked` 的输入别名）。

缺证据、未知状态、`blocked` 或未批准的 `needs_approval` 都会进入 `blockers`，`ready=false`。`v2-binary` 和 `permission` 作为旧 key 别名分别映射到 `pinned-binary` 和 `credentials`。前端仍可继续使用 `GET /api/preflight` 的主机能力矩阵；两个入口的 key 和状态词汇保持一致。

## 风险信号与验证矩阵

`internal/preset/risk.go` 固定四信号到四专用门：`permission→risk-permission`、`migration→risk-migration`、`concurrency→risk-concurrency`、`budget→risk-budget`。未知信号直接报错，不静默少门；`budget` 的失败策略是 `human`；不可逆变更只生成 `risk-irreversible-confirm` 人工门。

`internal/preset/verify.go` 的 `EvaluateVerify` 汇总 pass/fail/unverified 行，并在以下任一条件成立时 `blockMerge=true`：失败或未验证行、代码 head 与评审 head 不一致、规格哈希与评审哈希不一致、缺独立评审、缺人工批准、验证矩阵为空。`GovernanceGate` 把阻断原因原样交给合并入口。
