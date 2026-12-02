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
