# 前端对预设与执行前检查字段的消费

本仓库的原生页面从共享 API 读取下列**可选**字段。字段缺失时页面只显示占位文案，不猜测能力状态、也不阻止已有编辑行为。

| 页面 | 来源 | 读取字段 | 缺失时 |
| --- | --- | --- | --- |
| 能力资产（`web/app/assets.js`） | 资产对象 | `source.provider` / `source.repo` / `source.commit`、`latestVersion`、`readonlyTemplate`（含同义字段） | 不显示来源、版本与只读模板徽标 |
| 角色定义（`web/app/agents.js`） | 角色对象 | `id` 以 `preset-role-` 开头 | 不显示「预设角色」徽标；仍可编辑 |
| 流程模板（`web/app/sops.js`） | 流程模板对象 | `id` 以 `preset-` 开头、`deliveryTier`、`presetRelease`、`presetVersion` | 只显示通用卡片，风险档写「未设置」 |
| 需求详情（`web/app/issue-drawer.js`） | `GET /api/issues/:id` | `specBinding.changeName` / `confirmedAt` / `invalidatedAt` / `invalidReason`、`tierDecision.tier` / `overrideNote` | 「未绑定」「未确认」「未设置」 |
| 项目配置 → 基本信息 → 执行前检查（`web/app/preflight.js`） | `GET /api/preflight` | `items[].key` / `status` / `reason` / `evidence` | 无返回项时显示提示，不伪造状态 |

## 执行前检查的调用约定

后端 `/api/preflight` 接受 `issueId` 或 `repositoryId`，不接受 `projectId`。项目配置页先用 `/api/preflight?projectId=...` 探测；若端点未提供或明确拒绝该参数（400/404），再用 `/api/repositories?projectId=...` 取第一个仓库 id，改为 `/api/preflight?repositoryId=...`。项目没有仓库时显示提示，不发伪造的检查结果。

十项 key 的顺序由服务端契约固定：`pinned-binary`、`plugin`、`skills`、`agents`、`route-hook`、`models`、`openspec`、`credentials`、`budget`、`reviewer`。前端按该顺序渲染，未知 key 追加在尾部。状态文案为 `supported → 已支持`、`blocked → 已阻塞`、`needs_approval → 需批准`、`unverified → 未验证`；其他状态按未验证处理。`reason` 逐字显示（仅做 HTML 转义），缺失时显示「未提供原因」。未验证项绝不显示为已支持。

状态使用 Harness 令牌着色与图标，不铺常驻彩色底；插入节点后调用 `AgentFlowHarnessIcons.hydrate()`，动效遵守 `prefers-reduced-motion`。

状态映射的纯函数 `formatPreflightItem()` 与顺序函数 `orderPreflightItems()` 可直接单测：`node --test web/app/preflight.test.mjs`。

## 预设组合目录

`GET /api/preset-combos` 返回 `{items:[...]}`。每项含 `id`、`name`、`description`、`deliveryTier`、`lane`、`readonlyTemplate` 和 `flow`；`flow.nodes` 是只读图。前端只展示组合，不把 `readonlyTemplate` 当成可编辑权限。

`POST /api/preset-combos/preflight` 返回 `{comboId, items, blockers, ready}`。`items` 的十个 key 与 `GET /api/preflight` 一致，顺序固定；`blockers` 逐字展示，`ready=false` 时不得启动。`needs_approval` 只有在 `approvals` 显式包含该 key 时才放行。
