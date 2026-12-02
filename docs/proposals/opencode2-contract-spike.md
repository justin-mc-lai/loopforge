# OpenCode 2 契约实测（Issue #18 PR0）

状态：已完成，待人工确认。本文只记录实测，不含产品代码改动。

## 环境与来源

| 项 | 值 |
| --- | --- |
| 宿主 | macOS arm64，Docker 29.5.2（Colima Linux arm64 VM） |
| 实测环境 | `node:22-bookworm` 容器（glibc，无网络依赖） |
| OpenCode | `v2.4.3`，来自 npm `@opencode/cli-linux-arm64@2.4.3` |
| 分发 tarball | `cli-linux-arm64-2.4.3.tgz`，sha512 `oDzDRdet9y+pKrhpKpbLxBgijo21QmnrXyj5FpkZYCrnCa/vU1Jq9dVDJDpX1iggM4vn0TRbwUvE4CzlxwgcgA==`（与 registry integrity 一致） |
| 二进制 sha256 | `fc5b7d0be9244aa524cc462a9680206199ee1495f86f697c755168af7b9f48c9` |
| pstack | 本机 `pstack-claude` `b9ad502`，包版本 `0.9.161`，目录 `plugins/pstack`，只读挂载 |
| 插件入口 | `plugins/pstack/opencode/index.js`，通过 config `plugins: ["/pstack/opencode"]` 按目录加载 |
| 模型 | 本地 mock（OpenAI 兼容，SSE），不调用真实模型，保证可重复 |

安装路径结论：OpenCode 2 不走 `opencode-ai` npm 包，也不走 `opencode.ai/install`（该脚本明确拒绝 2.x）。官方 2.x 安装入口是 `https://opencode.ai/v2/install`，实际按平台从 npm 取 `@opencode/cli-<os>-<arch>`。固定版本时应记录 tarball sha512 与解压后二进制 sha256。

## 验证方法

1. 私有 HOME 与 `XDG_CONFIG_HOME`，配置写入 `$XDG_CONFIG_HOME/opencode/opencode.json`，`plugins` 指向 `/pstack/opencode`，provider 指向本地 mock。
2. mock 记录每一次 `/v1/chat/completions` 的 system prompt，并据此判断根/子会话。
3. mock 在根会话里返回一次 `subagent` 工具调用，参数为 `agent=pstack:poteto-agent`、`description`、`prompt`。
4. `opencode debug agents` 列出注册代理；`opencode --version` 与 `sha256sum` 记录二进制。
5. 负向对照：`session hook: off`；以及从 config 移除 `plugins`。

## 结果

正向运行（`opencode run --format json --auto`）：

| 检查 | 结果 | 证据 |
| --- | --- | --- |
| 根会话注入 pstack 路由指令 | PASS | 3/3 根请求的 system 含 `You have pstack` |
| 技能全部注册 | PASS（由插件自身守卫证明） | 注入条件要求每个 `pstack-*` 技能都已注册且路径一致，缺一即不注入 |
| `pstack:poteto-agent` 注册 | PASS | `opencode debug agents` 列出 11 个 `pstack*` 代理；`subagent` 调用成功创建子会话 |
| 子会话创建 | PASS | 工具输出含后台子会话 `ses_dc99c5badffe...` |
| 子会话不重复注入 | PASS | 1/1 子会话请求的 system 不含路由指令 |

负向对照：

| 条件 | 结果 |
| --- | --- |
| `session hook: off` | 根会话注入 0/3，其余检查不变 |
| config 移除 `plugins` | 注入 0/2，`pstack:poteto-agent` 缺失，子会话未创建 |

## 事件契约（影响 LoopForge 适配）

- 子代理工具名是 **`subagent`**，不是 `task`；输入字段为 `agent`、`description`、`prompt`（`sessionID`/`model` 可选且校验格式）。
- 子代理默认后台运行；父会话的 `--format json` 事件流只有父会话的 9 条事件，全部属于同一 `sessionID`，**不含子会话事件，也没有 `parent_tool_use_id`**。子会话 ID 只出现在 `subagent` 工具输出的文本里。
- 结论：LoopForge 若要统计子代理预算或证据，必须解析 `subagent` 工具输入/输出，或读取子会话存储；不能沿用 Claude 的 `parent_tool_use_id` 关联方式。
- `opencode plugin list` 对按路径加载的插件显示 `No plugins found`，不能作为“插件已加载”的预检证据。可用 `opencode debug agents` 加路由注入实测替代。

## 对落地方案的影响

1. pstack 可直接按目录加载，不需要包装 `index.js`，也不需要把 package.json 当插件入口。
2. 必须保留 `opencode.json` 中的 `plugins` 与 `providers`；现在 LoopForge 的整份覆盖会破坏这一点。
3. 私有 HOME 足够，`XDG_CONFIG_HOME` 不是必需；但显式设置更稳，pstack 的 `pstack-models.md` 读取也走同一目录。
4. 版本固定要记 tarball sha512 与二进制 sha256，安装脚本需拒绝非 2.x。
5. 预检不能依赖 `plugin list`；以 `debug agents`、根会话注入实测为准。
6. 子代理可观测性需要单独设计；当前只能看到 `subagent` 工具调用本身。

## 未验证

- 真实模型的自动路由命中率（本次用 mock，只验证加载与注入，不验证模型选择技能的行为）。
- Linux x64 与 musl 目标。
- 能力包 materialize 到沙箱后按路径加载（本次是只读挂载）。
- `opencode.json` 与 MCP 写入共存（需要先改 LoopForge 的整份覆盖逻辑）。

## 复现

```bash
cd .audit/issue-18-spike
docker run --rm -v "$PWD:/spike" \
  -v /Users/hainagou-laikunqi/Developer/personal/pstack-claude/plugins/pstack:/pstack:ro \
  node:22-bookworm bash /spike/run-spike.sh /spike/out
```

产物：`out/requests.jsonl`（每次请求的 system 摘要与判定）、`out/events.jsonl`（OpenCode 事件）、`out/agents.json`、`out/verify.txt`；负向对照在 `out-hook-off/`、`out-no-plugin/`。
