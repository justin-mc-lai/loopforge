# OpenCode 2 固定运行时与配置合成（Issue #18 / PR11）

状态：实现与实测完成，待评审。分支 `feat/p11-opencode2-runtime`，基线 `main`。

## 为什么固定版本

OpenCode 1 与 OpenCode 2 是两套命令面：npm 包不同（2.x 是 `@opencode/cli-<os>-<arch>`），配置键不同，子代理工具也不同（2.x 是 `subagent`，不是 `task`）。跟 npm `latest` 会在 1.x 与 2.x 之间漂移，所以平台固定 `2.4.3`，并把哈希写进代码。

| 平台 | 安装包 | 归档 SHA-512 | 二进制 SHA-256 |
| --- | --- | --- | --- |
| linux/arm64 | `@opencode/cli-linux-arm64` | `oDzDRdet…wgcgA==` | `fc5b7d0b…7b9f48c9` |
| linux/amd64 | `@opencode/cli-linux-x64` | `omqmwxOa…O8NaA==` | `a96b460e…4ea184` |
| darwin/arm64 | `@opencode/cli-darwin-arm64` | `KFNPhfu4…HZEw==` | `2e6df47d…366c10f8` |
| darwin/amd64 | `@opencode/cli-darwin-x64` | `MPsTitWk…sje1g==` | `524fac8c…48d63` |

实现：

- `internal/runtime/cli_pinned.go`：按 `runtime.GOOS/GOARCH` 下载固定归档，先校验归档 SHA-512，再校验解压后二进制 SHA-256，最后原子替换 `<cli>/opencode/2.4.3/opencode`。已安装且哈希一致时直接复用。
- 会话沙箱（`dockerCLISetup`）用同一张表在容器内安装；Node/npm 之外不引入新依赖，校验用容器已要求的 `python3`。
- `Dockerfile` 按 `TARGETARCH` 把同一个归档装进 `/usr/local/bin/opencode`，构建时校验 tarball SHA-256，并执行 `opencode --version`。
- 不支持平台（如 musl、Windows）直接报错，不回落 1.x。

## 配置合成

`WriteAgentCLIMCPConfig` 原来对 OpenCode 整份覆盖。现在先读现有 `opencode.json`，只改平台拥有的键：

- 写入：`$schema`、`mcp`、`permission`、`autoupdate`、`share`
- 保留：`plugins`、`instructions`、`agents`、`skills`、`providers`、`provider` 及其他未知键
- 现有文件不是合法 JSON 对象时拒绝写入，不静默替换

私有 HOME 同时生成 `.config/opencode/pstack-models.md`，角色模型指向本次运行的 `agentflow/<model>`；没有模型时用 `inherit-parent`。OpenCode 子进程的 `XDG_CONFIG_HOME` 固定到该私有 HOME，避免读到宿主的 pstack 配置。

## OpenCode 2 配置键实测（重要）

用本地 mock provider 统计实际 `/chat/completions` 请求数；0 表示模型根本没被调用：

| `providers` | 连接方式 | 请求数 |
| --- | --- | --- |
| `npm` + `options` | OpenCode 1 写法 | 0 |
| `npm` + `settings` | 混合 | 0 |
| `package` + `options` | 混合 | 0 |
| `package` + `settings` | OpenCode 2 写法 | 3 |

因此 `ApplyAgentCLICredential` 的 OpenCode 分支已改为：

- `provider` → `providers`
- `npm` → `package`（值加 `aisdk:` 前缀）
- `options` → `settings`

`permission` 与 `autoupdate` 仍被 2.x 接受并转换，`debug config` 里显示为 `permissions` 数组和 `update: "disable"`；只读模式的 `deny` 规则也正确落到 `effect: "deny"`（`task` 转为 `subagent`）。

## 可更新 CLI 与固定运行时分离

- `managedcli`：`opencode` 标记 `Pinned`，不进入更新 allowlist；只列固定 CLI 的 allowlist 返回空集合（表示“不更新”，而不是回落默认集合）。`UpdateProvider`/`Rollback` 对固定 CLI 直接拒绝。
- runner 原生自更新（`opencode upgrade`）对固定 CLI 返回 `manual`，提示通过平台镜像更新。

## 实测结果

环境：Linux arm64 容器（`node:22-bookworm`），OpenCode `v2.4.3`，二进制 sha256 `fc5b7d0b…`，pstack `b9ad502` 只读挂载，配置由平台函数生成。

| 检查 | 结果 |
| --- | --- |
| 归档/二进制哈希 | PASS，与代码表一致 |
| `debug agents` 含 `pstack:poteto-agent` | PASS（4 个 pstack 代理） |
| 根会话注入 pstack 路由指令 | PASS，3/3 根请求 |
| 子会话创建 | PASS，1 个子请求 |
| 子会话不重复注入 | PASS，0/1 |
| 第二次 MCP 写入后 `plugins`/`instructions`/`agents`/`skills` 仍在 | PASS |
| 带 `OPENCODE_CONFIG_CONTENT` 时插件仍加载 | PASS（路由指令仍注入） |

负向对照（PR0 记录）：`session hook: off` 时注入 0/3；移除 `plugins` 后代理缺失、子会话不创建。

## 仍未覆盖

- 真实模型的自动路由命中率（本次 mock 只验证加载、注入与配置形状）。
- `OPENCODE_CONFIG_CONTENT` 的 `instructions` 会覆盖文件里的 `instructions`：pstack 路由 hook 不受影响（插件直接读文件），但 pstack 的角色模型表需要 PR13 的预置配置把它并入环境内容。
- 能力包 500 文件上限尚未放宽（PR10），pstack 667 文件仍装不进能力包。
- Linux musl 与 Windows 平台未提供固定版本。
