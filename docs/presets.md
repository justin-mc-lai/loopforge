# Preset releases

A preset release is a versioned, explicitly imported bundle of capability
package versions. It never edits a user's copied skills, rules, agents or other
catalog assets: importing a release only pins immutable package versions in
the database. Upgrading a preset means publishing a new release version and
importing it; existing user copies stay untouched.

The server does not import presets at startup. `scripts/install-schema-extensions.sh`
and `start.sh` deliberately leave import out.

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

`deploy/presets/v1` is the minimal shipped release: one package
(`preset-core`) with three real placeholder files. It is a format example,
not a copy of any host-specific skill collection.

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

三条模板引用同一组 `shared: true` 的角色：`规格`、`设计`、`实现`、`测试`、`评审`、`风险`。每个角色有自己的 executor/model 组合；评审与实现至少模型不同。`explore` 复用设计角色，`mr` 复用实现角色，高风险专项节点复用风险角色。

## 风险档降级门

需求用 `Issue.tierDecision` 记录自己的风险档。由 `high_risk` 降到 `complex` 或 `small` 时，必须同时提供非空 `overrideNote` 和正数 `decidedBy`，否则 `ValidateTierDowngrade` 返回 `blocked` 错误。升级或同档调整不需要覆盖说明。
