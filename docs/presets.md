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

三条模板引用同一组 `shared: true` 的角色：`规格`、`设计`、`实现`、`测试`、`评审`、`风险`。每个角色有自己的 executor/model 组合；评审与实现至少模型不同。`explore` 复用设计角色，`mr` 复用实现角色，高风险专项节点复用风险角色。

## 风险档降级门

需求用 `Issue.tierDecision` 记录自己的风险档。由 `high_risk` 降到 `complex` 或 `small` 时，必须同时提供非空 `overrideNote` 和正数 `decidedBy`，否则 `ValidateTierDowngrade` 返回 `blocked` 错误。升级或同档调整不需要覆盖说明。
