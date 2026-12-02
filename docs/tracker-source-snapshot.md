# 需求来源快照与稳定外部链接（P01 契约）

本文是 P01 交付的共享契约，P02/P03/P04/P05 只通过这里定义的字段消费来源数据。它回答两件事：

1. 外部工单里的“人”和平台里的“执行人”如何分开。
2. 同一个外部工单如何被稳定识别，而不依赖本地 ID、目标仓库或显示名。

范围：只定义类型、存储、读取和同步保护规则。不包含网络适配器、提供方解析、UI、调度或生产数据。

## 一句话模型

- `Issue.SourceSnapshot` 是来源连接器拥有的只读快照；`nil` 表示这条平台需求没有来源快照。
- `IssueSourceLink` 是外部身份到本地需求的唯一映射；键里没有目标仓库。
- `Issue.AssigneeUserID` 是平台执行责任人。外部负责人只出现在 `SourceSnapshot.People`，永远不写入 `AssigneeUserID`。
- 每个来源字段都有显式覆盖状态；`absent` / `unavailable` / `unsupported` 的字段值必须为空，不得用零值冒充已读到的数据。

## 稳定键

```text
provider + organization + space + work_item_type + external_id
```

| 规则 | 说明 |
| --- | --- |
| 规范化 | `provider`、`organization`、`space`、`work_item_type` 去空白并转小写；`external_id` 只去空白，保留大小写。 |
| 不含仓库 | 同一源单可以被不同本地项目/仓库交付，但只能链接到一个本地需求；目标仓库不参与身份。 |
| 大小写 | `external_id` 区分大小写。MySQL 的 `issue_source_links.external_id` 列使用 `utf8mb4_bin`，否则默认的 `utf8mb4_unicode_ci` 会把 `AbC` 和 `abc` 并成同一个唯一键。其余键列仍不区分大小写。 |
| 作用域 | 相同 `external_id` 在两个组织或两个空间下是不同键；不同 `work_item_type` 也是不同键。 |
| 基数 | 一个键最多链接一个 `issue_id`；一个 `issue_id` 最多一条链接。 |
| 冲突 | 第二个本地需求写入已占用的键返回 `ErrIssueSourceKeyConflict`，事务回滚，不抢占、不合并。 |
| 幂等 | 同一键重复写入只保留一行，`created_at` 保持首次时间，`updated_at` 刷新。 |

示例（匿名）：

```text
github   / example-org / example-repo / issue / 42
yunxiao  / org-100     / space-200    / bug   / abc-def
```

## 覆盖状态

| 状态 | 含义 | 值的要求 |
| --- | --- | --- |
| `present` | 来源返回了非空值 | 核心字段必须非空；人员必须有 `externalId` |
| `empty` | 来源返回了该字段，值本身为空（无负责人、空正文、0 条评论、0 个附件） | 字符串/对象为空；计数为 0（或省略）；正文哈希按契约填写 |
| `absent` | 该来源没有这个字段 | 值必须为空 |
| `unavailable` | 字段存在，但本次读取失败（权限、局部失败、限流） | 值必须为空，`detail` 记录原因 |
| `unsupported` | 提供方有该概念，当前连接器版本未映射 | 值必须为空 |

`IssueSourceSnapshot.Validate()` 要求 18 个核心字段每个都有一条覆盖记录。缺一条即报错，不会按零值静默通过。P03 的连接器负责为每次读取生成完整覆盖表。

## 字段映射矩阵

“保护规则”列说明本地编辑与下一次同步相遇时谁赢。

| 来源字段 | 平台/快照字段 | 覆盖状态 | 保护规则 |
| --- | --- | --- | --- |
| provider / organization / space / work item type / external ID | `SourceSnapshot.*`、`issue_source_links.*` | 身份字段，必须存在（organization/space 可为空串） | 组成稳定键；同步不得改名本地 ID，也不得把仓库写进键 |
| serial number | `SourceSnapshot.SerialNumber` | present / empty / absent / unavailable / unsupported | 只用于显示；身份只用 `externalId` |
| source URL | `SourceSnapshot.URL` | 同上 | 只读展示；不用于本地路由或权限判断；只接受绝对 http(s) URL，拒绝 `javascript:`/`data:` 等 scheme |
| title | `SourceSnapshot.Title`，首次导入可映射 `Issue.Title` | 同上 | `Issue.Title` 是来源拥有字段，同步可以刷新；本地标题编辑不在 P01 保护范围 |
| source status (id/name/category) | `SourceSnapshot.Status` | 同上 | 本地 `Issue.Status` 永远由平台拥有，同步不覆盖；`TrackerClosed()` 只读 `ExternalRef`，不读快照状态 |
| priority (raw/display/normalized) | `SourceSnapshot.Priority` | 同上 | `Normalized` 未映射时留空，绝不猜一个平台优先级 |
| assignee | `SourceSnapshot.People.Assignee` | 同上 | 只读外部负责人；绝不写 `Issue.AssigneeUserID` |
| creator / modifier / verifier / participants | `SourceSnapshot.People.*` | 每个位置一条覆盖 | 只读；人员身份是 provider/scope/external user ID，显示名不参与身份；头像只接受绝对 http(s) URL |
| created / modified / status-changed | `SourceSnapshot.CreatedAt/ModifiedAt/StatusChangedAt` | 每个时间一条覆盖 | 来源时间只读；平台 `Issue.CreatedAt` 仍是本地入库时间 |
| description format + source content hash | `SourceSnapshot.Description` | 一条覆盖 | 本地 `Issue.Description` 是工作副本：正文覆盖状态为 `present`/`empty` 且来源哈希未变时同步保留本地正文；哈希变化时才接受来源正文；`absent`/`unavailable`/`unsupported` 永远保留本地正文；首次入库接受来源正文 |
| comment count / attachment count | `SourceSnapshot.CommentCount/AttachmentCount` | 各一条覆盖 | 只读计数；不创建任务、不拉取附件 |
| intake / synced time | `SourceSnapshot.IntakeAt/SyncedAt` | 平台字段 | `IntakeAt` 首次写入后每次同步保留；`SyncedAt` 取连接器本次成功读取时间 |
| field coverage | `SourceSnapshot.Fields` | 必填列表 | 缺项、重复、未知状态或“状态与值不一致”都会让写入失败 |

## 读取面

| 端点 | 行为 |
| --- | --- |
| `GET /api/issues/:id` | 始终返回完整的 `issue.sourceSnapshot`；有链接时额外返回顶层 `sourceLink`；`issue.assigneeUserId` 是平台执行责任人。 |
| `GET /api/issues` | 默认不返回 `sourceSnapshot`，避免列表为每行传输完整快照；传 `includeSourceSnapshot=1`（或 `true`/`yes`）显式获取。`assigneeUserId` 始终保留。 |
| `PUT/POST /api/issues` | 客户端提交的 `sourceSnapshot` 被忽略；已存的快照原样保留，客户端不能伪造来源数据，也不能用普通写入清空。 |
| `IssuesRepo.ClearIssueSource` | 唯一明确的清空路径：同一事务删除快照与 `issue_source_links` 行，需求本身保留。P01 不暴露 HTTP 清空端点。 |

详情响应不会静默丢字段。列表的默认精简是显式契约，不是字段缺失。`sourceLink` 与 `sourceSnapshot` 同生同灭，详情不会出现只有链接没有快照的状态。快照行存在但读取或解码失败时，详情与 `includeSourceSnapshot=1` 列表返回 500，不伪装成“没有快照”。

## 存储与同步

- 链接表：`issue_source_links`，主键 `issue_id`，唯一键 `(provider, organization, space, work_item_type, external_id)`。
- 快照表：`issue_source_snapshots`，主键 `issue_id`，`payload` 存完整快照 JSON。`issues.payload` 不再携带快照，列表读取保持旧成本；详情读取再附加。
- 脚本：`migrations/050_issue_source_links.sql`；`repo.Open()` 的增量 AutoMigrate 也会补建同样两张表，代码不写启动迁移或 seed。
- 归属：`IssuesRepo` 拥有链接与快照；`Store` 不新增领域方法。
- 读：`IssueSourceLink(issueID)`、`IssueBySourceKey(key)`、`SourceSnapshot(issueID)`、`SourceSnapshotStrict(issueID)`、`SourceSnapshotsFor(issueIDs)`、`IssuesWithSourceSnapshotsStrict()`。`IssuesWithSourceSnapshots()` 是旧的整表批量读取，解码失败时退回精简列表，读路径不应使用。
- 写：`PutSyncedIssue` 在同一事务里写 issue、快照和 link；`PutIssueSourceLink` 供 P04 显式回填；`ClearIssueSource` 是唯一明确的清空路径。
- 普通写保护（`PutIssue`，含 delivery/MR 对账这类读 `Issues()` 后再写回的调用）：传入 `SourceSnapshot == nil` 时保留已存快照和链接。读列表不带快照，不代表来源数据被删除。
- 同步保护（`PutSyncedIssue`）：
  - 本地 `Status`、`CloseSource`、`AutomationState`、`AssigneeType/ID/UserID`、`Clarification` 不被覆盖。
  - 本地仓库选择（`RepositoryID/RepositoryIDs/RepositoryBranches/BaseBranch`）、`WorkflowID`、`PlaybookID`、`SOPBindings`、`Kind`、`Priority`、`ExternalRef` 在传入值为空/缺省时保留。
  - 交付记录（`DeliveryState/DeliveryMRURL/DeliveryMRState/DeliveryMRs/DeliveryUpdatedAt`）在传入值为空/缺省时保留。
  - 传入 `SourceSnapshot == nil` 时保留已存快照和本地描述；有已存快照时，只有正文覆盖状态为 `present` 或 `empty` 且来源哈希变化才替换描述；`absent`、`unavailable`、`unsupported` 一律保留本地正文，不论是否已有快照。旧工单收到首个快照时同样按覆盖规则处理：没有已存快照只代表没有可比的旧哈希，不代表可以拿未知正文覆盖本地描述。详情读取失败不得用空值覆盖。
  - 显式替换为非空快照才更新快照；显式清空快照只能走 `ClearIssueSource`，普通 `PutIssue` 和 `PutSyncedIssue` 的 nil 快照都表示“保留”。已存快照行读取或解码失败时，普通写入报错而不是删掉快照只留下链接。
- 旧工单（没有快照、没有链接）走原有路径，标题/正文刷新与本地状态保护保持今天的行为。

## 后续 PR 的消费方式

- P02：只读能力识别，不写来源快照。
- P03：连接器填充 `IssueSourceSnapshot` 和完整 `Fields`；导入走 `PutSyncedIssue`，重复导入由稳定键收敛。
- P04：用 `PutIssueSourceLink` 显式回填旧 `yx-*` 条目；不改本地 ID，不批量改 `AssigneeUserID`。
- P05：列表默认精简，读来源字段时按需取详情或显式请求 `includeSourceSnapshot`；外部负责人与执行责任人分开展示。
