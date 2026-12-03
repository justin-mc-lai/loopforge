# Preset delivery 验证记录

日期：2026-12-03
集成分支：`fix/p16-preset-evidence`（含 PR01-PR16）
集成基线：`integration/preset-delivery-base` = `21ddd9b`（本地 main + 编译修复）
PR07 栈顶：`8a28216`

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

## 未验证 / gated

- PR16 live 场景：`AGENTFLOW_E2E_PRESET_READY=1` 未开启，需合并部署后执行。
- 真实升级/回退演练：需要 Compose/staging 环境；当前只有 dry-run 脚本与文档。
- 浏览器端到端走查：未执行；前端单测通过。
