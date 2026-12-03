# Preset delivery 验证记录

日期：2026-12-03
状态：PR01-PR16 已 fast-forward 合入 `main`（`25b00e2`），pstack/OpenSpec 默认安装随后合入 `8abbcd37`；当前部署到本机 Compose。
部署镜像：`loopforge-platform:local`（源码构建，commit `8abbcd37`）
入口：`http://127.0.0.1:8090`
集成基线：`integration/preset-delivery-base` = `fdac08b`
PR07 栈顶：`41f0c98`

## 通过项

| 命令 | 结果 |
|---|---|
| `go build ./...` | pass |
| `go vet ./internal/flow ./internal/preset ./internal/domain ./internal/repo ./internal/httpapi` | pass |
| `go test ./internal/flow ./internal/preset ./internal/domain ./internal/repo` | pass |
| `go test ./internal/httpapi -run 'TestPreset|TestPreflight|TestCatalog|TestAgent|TestRepository'` | pass |
| `go test ./internal/engine -run 'TestApplyRiskSignalGates|TestHighRisk|TestReviewIndependence|TestSelectVerification'` | pass |
| `go test ./internal/managedcli ./internal/runner` | pass |
| `node --test e2e/unit/preset-delivery-chain.test.mjs e2e/unit/openspec-change-hash.test.mjs e2e/unit/preset-risk-gates.test.mjs e2e/unit/preset-precheck.test.mjs` | 21 pass |
| `node --test web/app/preflight.test.mjs` | 5 pass |
| OpenAPI YAML parse（`docs/api/openapi.yaml`） | pass；新增 3 个路径和 `PresetCombo` schema |

## 与 main 相同的基线失败

以下失败在 `main`（`21ddd9b`）与集成分支上均可复现，未由本栈引入：

| 包 | 测试 | 环境原因 |
|---|---|---|
| `internal/httpapi` | `TestInstallCLIPutsOpenCodeOnTheConversationPath` | 本机 OpenCode CLI/安装路径 |
| `internal/httpapi` | `TestBrowserStreamPushesFramesAndRunsCommands` | Chromium/browser stream |
| `internal/engine` | `TestEnsureRunBrowserRestoresReclaimedWorkspaceWithStaleRun` | 本机 workspace/browser |
| `internal/runtime` | 8 个 Docker/path 相关测试 | 本机 Docker 不可用；与 main 基线一致（见 `.audit/issue-18-run/state.md`） |

全量 `go test ./internal/httpapi` 与 `go test ./internal/engine` 的结果只包含上述失败；`internal/flow`、`internal/preset`、`internal/domain`、`internal/repo` 全绿。

## 部署与 live 验收（2026-12-03）

部署命令：

```bash
./start.sh dev
```

结果：`loopforge-platform:local` 构建成功，platform 容器 healthy；启动时应用了
`migrations/seed/001-004`。preset release v1 显式导入成功：

```text
imported preset v1 v1 (6d3fa21c...): 1 package version(s)
v1  1  6d3fa21c...  preset-core  1  11a4490f...  OK
```

live 检查（真实 API）：

- `GET /api/preset-combos`：8 个只读组合，`preset-small-change` 6 节点。
- `GET /api/preset-combos/preset-small-change`：200。
- `POST /api/preset-combos/preflight`：十项 key；全 supported 时 `ready=true`；缺 `reviewer` 时 `ready=false` 且 blocker 为 `reviewer:unverified`。
- `GET /api/workflows`：seed 模板 `preset-small-change`、`preset-complex-requirement`、`preset-high-risk-change`、`high-risk-gated-delivery` 均存在。
- 仓库 SOP：两个仓库绑定同一 workflow，第二个返回 409；绑定中删除 workflow 返回 409；解绑后可删。
- AI 员工：两个员工绑定同一 workflow，第二个返回 409；绑定中删除 workflow 返回 409；解绑后可删。
- `AGENTFLOW_E2E_PRESET_READY=1 node --test e2e/api/76-preset-combos.test.mjs e2e/api/preset-delivery.test.mjs`：7 pass。
- `node --test e2e/api/74-preset-base-coverage.test.mjs`：1 pass。

## 未验证 / gated

- 完整模型执行链：本机部署未配置真实 executor 凭据，未启动会调用模型的 LOOP。
- OpenSpec 真实 change 失效/重确认：live 测试当前是 skeleton，契约由单测覆盖。
- 真实升级/回退演练：当前为本地 Compose 首次部署，未做旧实例升级与回退演练。
- 浏览器端到端走查：未执行；前端单测通过。

## 路由覆盖

- `e2e/api/74-preset-base-coverage.test.mjs`：覆盖 capability package 列表、evolution budget、SOP assertions、baseline reset、wake 五个基础路由。
- `e2e/api/76-preset-combos.test.mjs`：覆盖 `GET /api/preset-combos`、`GET /api/preset-combos/:id`、`POST /api/preset-combos/preflight` 三个新路由。
- 这些测试放在集成基线与 PR04 分支，确保每个栈式 PR 的 browser job 仍达到 85% 路由覆盖阈值。

## pstack + OpenSpec 默认安装与真实模型链路（2026-12-03）

默认安装：

- 镜像内置 OpenSpec `2.2.0`（linux-amd64/arm64，构建期 SHA-256 校验）、OpenCode `2.4.3`。
- `deploy/presets/v2` 是 MIT pstack 包（667 文件，6.2 MB，upstream `b9ad502`）。
- 安装器在应用 `migrations/seed/*.sql` 前显式导入 v2；seed 003/004 的六个共享角色改为 `opencode` 并绑定 `pstack@1`。
- 运行时把 pstack materialize 到 `.agentflow/capability/pstack`，OpenCode 从 `plugins` 加载 `opencode/index.js`；pstack model sheet 写入私有 HOME。
- 复核：`openspec --version` = 2.2.0；`opencode --version` = 2.4.3；pstack 68 skills；运行日志出现 `loading plugin .../pstack/opencode`。

真实模型低风险链（`preset-small-accept-1796270288`，run `run-1796271328867818686`）：

- 六个节点 `spec → implement → test → review → mr → accept` 全部 `succeeded`，人工 accept 已批准。
- 产物：`hello.txt`（`hello pstack 2`）、`verify.sh`（输出 `OK`）、`spec.md`、`implementation.md`、`test-report.md`、`review.md`、`mr-body.md`。
- 评审节点记录 `reviewIndependence`；评审角色与实现角色为不同 agent。
- pstack 插件在评审调用的 OpenCode 日志中成功加载。

真实模型高风险样例（`high-risk-accept-1796271610`，run `run-1796271624449176825`，只声明 `migration`）：

- `spec → implement → specialty-verify → rollback-verify → accept` 全部 `succeeded`。
- `specialty-verify` 只执行 `risk-migration` 命令门（日志 `PASS migration-verify`）；`permission`/`concurrency`/`budget` 门未执行。
- `rollback-verify` 要求 `rollback.md`、`rollback-feasibility.md` 和人工批准；人工批准后通过。
- 未命中信号没有生成无关门，符合“高风险只跑命中专项”。

真实模型 OpenSpec 低风险链（`preset-os-accept-1796272990`，run `run-1796272996499971883`）：

- 六个节点全部 `succeeded`，人工 accept 已批准。
- 工作区生成 `openspec/changes/add-hello/`（proposal/design/tasks/spec delta）和 `openspec/config.yaml`。
- `test-report.md` 与 `review.md` 均记录真实执行：`openspec validate add-hello --strict` 返回
  `Change 'add-hello' is valid`；`openspec validate --all --strict` 为 1 passed / 0 failed。
- 评审节点独立重跑了 OpenSpec validate 与产物检查，未只采信上游报告。
- pstack 插件在同一次运行中加载；六个角色均为 `opencode` + `pstack@1`。

未验证：

- 真实 GitHub MR：本次运行没有绑定代码仓库，`mr` 节点只产出 `mr-body.md`。
- OpenSpec 平台绑定/哈希失效/重确认 API：未在本次运行中调用；本次只验证了真实 change 创建与 `openspec validate --strict`。
- 远端 staging/生产部署：本次是本机 Compose。
