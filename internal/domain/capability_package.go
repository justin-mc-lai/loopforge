package domain

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Capability packages are the shared contract for a bundle of pstack-style
// skills, agents, hooks, scripts and references. A package version is
// immutable: its manifest records every file's bytes, mode and effect, and
// every entry carries an explicit support status. Nothing unknown defaults to
// supported.
const (
	CapabilityKindSkill     = "skill"
	CapabilityKindAgent     = "agent"
	CapabilityKindHook      = "hook"
	CapabilityKindScript    = "script"
	CapabilityKindPlugin    = "plugin"
	CapabilityKindReference = "reference"
	CapabilityKindOther     = "other"
)

const (
	CapabilityEffectNone    = "none"
	CapabilityEffectRead    = "read"
	CapabilityEffectWrite   = "write"
	CapabilityEffectNetwork = "network"
	CapabilityEffectProcess = "process"
)

const (
	CapabilityStatusSupported     = "supported"
	CapabilityStatusBlocked       = "blocked"
	CapabilityStatusNeedsApproval = "needs_approval"
	CapabilityStatusUnverified    = "unverified"
)

// RunAssetKindCapabilityPackage is the run asset pin kind that freezes a
// capability package version at run start.
const RunAssetKindCapabilityPackage = "capability_package"

// Import limits keep one package within a sandbox-sized payload. They match
// the skill upload limits; a package is a larger collection, not a bigger
// single file.
const (
	// CapabilityPackageMaxFiles bounds one in-memory package payload. Raising
	// this from 500 to 1000 lets a full preset fit a package, at the cost of a
	// larger JSON request body and a longer byte-level integrity scan both on
	// import and on every status check.
	CapabilityEntryMaxBytes   int64 = 10 << 20
	CapabilityPackageMaxBytes int64 = 64 << 20
	CapabilityPackageMaxFiles       = 1000
	// CapabilityPackagePathMaxBytes matches capability_package_files.path
	// VARCHAR(512). MySQL counts characters, so a byte cap is never looser.
	CapabilityPackagePathMaxBytes = 512
)

// CapabilityPackage is the stable identity of a bundle. Its metadata may be
// edited; every version below it stays immutable.
type CapabilityPackage struct {
	ID            string                  `json:"id"`
	Name          string                  `json:"name"`
	Description   string                  `json:"description,omitempty"`
	ProjectID     string                  `json:"projectId,omitempty"`
	Shared        bool                    `json:"shared,omitempty"`
	Source        CapabilityPackageSource `json:"source"`
	License       string                  `json:"license"`
	LatestVersion int                     `json:"latestVersion"`
	// Disabled stops new bindings from selecting the package. Existing runs
	// keep their pinned version and stay resolvable.
	Disabled  bool      `json:"disabled,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CapabilityPackageSource records where the bytes came from. Commit is the
// upstream revision the payload was taken from; it is empty for a local
// package that was not imported from a repository.
type CapabilityPackageSource struct {
	Provider string `json:"provider"`
	Repo     string `json:"repo,omitempty"`
	Commit   string `json:"commit,omitempty"`
}

// CapabilityPackageEntry is one file of a frozen package version.
type CapabilityPackageEntry struct {
	Path          string `json:"path"`
	Kind          string `json:"kind"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256"`
	UnixMode      uint32 `json:"unixMode"`
	Executable    bool   `json:"executable"`
	Effect        string `json:"effect"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
	SymlinkTarget string `json:"symlinkTarget,omitempty"`
}

// CapabilityDependency is something outside the package file tree that the
// bundle needs at run time. A required dependency that was not checked on the
// host stays unverified, never supported.
type CapabilityDependency struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // tool, package, model, skill, other
	Version  string `json:"version,omitempty"`
	Required bool   `json:"required,omitempty"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

// CapabilityHostRequirement names a host fact the package expects, such as an
// OS or a CLI binary. P08 records it; host probing belongs to the adapter PR.
type CapabilityHostRequirement struct {
	Kind     string `json:"kind"` // os, arch, cli, env, tool, other
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// CapabilityPackageVersion is the immutable manifest and policy of one
// package version. Repo rows are insert-only.
type CapabilityPackageVersion struct {
	PackageID        string                      `json:"packageId"`
	Version          int                         `json:"version"`
	ManifestHash     string                      `json:"manifestHash"`
	Entries          []CapabilityPackageEntry    `json:"entries"`
	Dependencies     []CapabilityDependency      `json:"dependencies,omitempty"`
	HostRequirements []CapabilityHostRequirement `json:"hostRequirements,omitempty"`
	CreatedAt        time.Time                   `json:"createdAt"`
	CreatedBy        int64                       `json:"createdBy,omitempty"`
}

// CapabilityPackageFile is the payload bytes of one manifest entry. Mode is
// the unix permission bits to write; symlink entries keep their target in the
// entry and their target text in Content so the manifest hash covers it.
type CapabilityPackageFile struct {
	Content       []byte
	Mode          uint32
	SymlinkTarget string
}

// CapabilityPackageUpload is one file in an import request. Content carries
// UTF-8 text, ContentBase64 binary bytes; exactly one of them is set.
type CapabilityPackageUpload struct {
	Content       string `json:"content,omitempty"`
	ContentBase64 string `json:"contentBase64,omitempty"`
	Mode          uint32 `json:"mode,omitempty"`
	SymlinkTarget string `json:"symlinkTarget,omitempty"`
}

// CapabilityManifestEntry is a caller-declared entry. Pointers distinguish
// "not declared" from a zero size or mode. Every declared field must agree
// with the payload bytes.
type CapabilityManifestEntry struct {
	Path          string  `json:"path"`
	Kind          string  `json:"kind,omitempty"`
	Size          *int64  `json:"size,omitempty"`
	SHA256        string  `json:"sha256,omitempty"`
	Mode          *uint32 `json:"mode,omitempty"`
	Executable    *bool   `json:"executable,omitempty"`
	Effect        string  `json:"effect,omitempty"`
	Status        string  `json:"status,omitempty"`
	Reason        string  `json:"reason,omitempty"`
	SymlinkTarget string  `json:"symlinkTarget,omitempty"`
}

// CapabilityPackageImport is a whole import request. The server builds the
// manifest from Files and cross-checks it against Entries; a manifest entry
// without payload fails the import.
type CapabilityPackageImport struct {
	Package          CapabilityPackage                  `json:"package"`
	Version          int                                `json:"version"`
	ManifestHash     string                             `json:"manifestHash,omitempty"`
	Entries          []CapabilityManifestEntry          `json:"entries,omitempty"`
	Files            map[string]CapabilityPackageUpload `json:"files"`
	Dependencies     []CapabilityDependency             `json:"dependencies,omitempty"`
	HostRequirements []CapabilityHostRequirement        `json:"hostRequirements,omitempty"`
	CreatedBy        int64                              `json:"createdBy,omitempty"`
}

// CapabilityEntryCheck is one entry's byte-level verification result.
type CapabilityEntryCheck struct {
	Path           string `json:"path"`
	Status         string `json:"status"`
	Reason         string `json:"reason,omitempty"`
	PathOK         bool   `json:"pathOk"`
	Present        bool   `json:"present"`
	SizeOK         bool   `json:"sizeOk"`
	HashOK         bool   `json:"hashOk"`
	ModeOK         bool   `json:"modeOk"`
	Size           int64  `json:"size"`
	ExpectedSize   int64  `json:"expectedSize"`
	SHA256         string `json:"sha256,omitempty"`
	ExpectedSHA256 string `json:"expectedSha256"`
	UnixMode       uint32 `json:"unixMode"`
	ExpectedMode   uint32 `json:"expectedMode"`
}

// CapabilityIntegrityReport proves that the stored payload still matches the
// frozen manifest. OK is false for a missing file, a byte mismatch, a mode
// change or a manifest hash that no longer describes the entries.
type CapabilityIntegrityReport struct {
	PackageID     string                 `json:"packageId"`
	Version       int                    `json:"version"`
	ManifestHash  string                 `json:"manifestHash"`
	ComputedHash  string                 `json:"computedHash"`
	ManifestMatch bool                   `json:"manifestMatch"`
	OK            bool                   `json:"ok"`
	CheckedAt     time.Time              `json:"checkedAt"`
	Entries       []CapabilityEntryCheck `json:"entries"`
	Unexpected    []string               `json:"unexpected,omitempty"`
	Missing       int                    `json:"missing"`
	Mismatched    int                    `json:"mismatched"`
}

// NormalizeCapabilityKind maps a declared kind to a stored one. The second
// result reports whether the input was a known kind; an empty input is
// unknown too, so the caller derives it from the path.
func NormalizeCapabilityKind(kind string) (string, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case CapabilityKindSkill, CapabilityKindAgent, CapabilityKindHook,
		CapabilityKindScript, CapabilityKindPlugin, CapabilityKindReference:
		return kind, true
	case CapabilityKindOther:
		return CapabilityKindOther, false
	}
	return CapabilityKindOther, false
}

// NormalizeCapabilityEffect maps a declared effect to a stored one.
func NormalizeCapabilityEffect(effect string) (string, bool) {
	effect = strings.ToLower(strings.TrimSpace(effect))
	switch effect {
	case CapabilityEffectNone, CapabilityEffectRead, CapabilityEffectWrite,
		CapabilityEffectNetwork, CapabilityEffectProcess:
		return effect, true
	}
	return CapabilityEffectNone, false
}

// NormalizeCapabilityStatus maps a declared status to a stored one. An empty
// status is not valid here; the caller applies its default.
func NormalizeCapabilityStatus(status string) (string, bool) {
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case CapabilityStatusSupported, CapabilityStatusBlocked,
		CapabilityStatusNeedsApproval, CapabilityStatusUnverified:
		return status, true
	}
	return CapabilityStatusUnverified, false
}

// CapabilityKindForPath classifies a package path. It never returns a kind
// that would imply trust: an unrecognized path is "other", which callers keep
// unverified.
func CapabilityKindForPath(p string) string {
	p = strings.ToLower(p)
	switch {
	case strings.HasPrefix(p, "skills/"):
		return CapabilityKindSkill
	case strings.HasPrefix(p, "agents/"), strings.HasPrefix(p, ".claude/agents/"), strings.HasPrefix(p, "plugins/agents/"):
		return CapabilityKindAgent
	case strings.HasPrefix(p, "hooks/"), strings.HasPrefix(p, ".claude/hooks/"), p == ".claude/settings.json":
		return CapabilityKindHook
	case strings.HasPrefix(p, "scripts/"), strings.HasPrefix(p, ".claude/scripts/"):
		return CapabilityKindScript
	case strings.HasPrefix(p, ".claude-plugin/"), strings.HasPrefix(p, "plugins/"):
		return CapabilityKindPlugin
	case strings.HasPrefix(p, "references/"), strings.HasPrefix(p, "docs/"), strings.HasPrefix(p, "rules/"):
		return CapabilityKindReference
	}
	switch path.Ext(p) {
	case ".md", ".txt", ".rst":
		return CapabilityKindReference
	case ".json", ".yaml", ".yml", ".toml":
		return CapabilityKindReference
	}
	base := path.Base(p)
	if base == "license" || base == "license.md" || base == "notice" || strings.HasPrefix(base, "readme") {
		return CapabilityKindReference
	}
	return CapabilityKindOther
}

// CapabilityEffectForFile applies the conservative default when the caller
// did not declare an effect. Anything executable is a process; no inferable
// effect is "none" (never "read": a text file can still be read by a script).
func CapabilityEffectForFile(p string, mode uint32, symlink bool) string {
	if symlink {
		return CapabilityEffectNone
	}
	if mode&0o111 != 0 {
		return CapabilityEffectProcess
	}
	switch path.Ext(strings.ToLower(p)) {
	case ".sh", ".bash", ".zsh", ".fish", ".py", ".rb", ".pl", ".js", ".mjs", ".ts", ".cmd", ".ps1":
		return CapabilityEffectProcess
	}
	return CapabilityEffectNone
}

// defaultCapabilityStatus never upgrades an entry. A side effect needs an
// explicit approval; a plain data file that passed integrity is supported.
func defaultCapabilityStatus(effect string) (string, string) {
	switch effect {
	case CapabilityEffectWrite, CapabilityEffectNetwork, CapabilityEffectProcess:
		return CapabilityStatusNeedsApproval, "条目声明了执行、写入或网络副作用，需要明确批准"
	case CapabilityEffectNone, CapabilityEffectRead:
		return CapabilityStatusSupported, ""
	}
	return CapabilityStatusUnverified, "未知副作用类型"
}

// CapabilityManifestHash covers the bytes, modes and link targets of the
// entries, not their policy fields, so two imports of the same payload hash
// the same even when an operator changes a status.
func CapabilityManifestHash(entries []CapabilityPackageEntry) string {
	sorted := make([]CapabilityPackageEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, e := range sorted {
		exec := "0"
		if e.Executable {
			exec = "1"
		}
		fmt.Fprintf(h, "%s\x00%s\x00%d\x00%d\x00%s\x00%s\n", e.Path, e.SHA256, e.Size, e.UnixMode, exec, e.SymlinkTarget)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// canonicalCapabilityPath accepts only a clean, relative slash path. Rejecting
// non-canonical spellings keeps two payload keys from naming one file, which
// would let a later write silently shadow an earlier one.
func canonicalCapabilityPath(name string) (string, error) {
	raw := strings.TrimSpace(name)
	if raw == "" {
		return "", fmt.Errorf("能力包路径为空")
	}
	if strings.ContainsAny(raw, "\\\x00:") {
		return "", fmt.Errorf("能力包路径 %q 含非法字符", name)
	}
	if strings.HasPrefix(raw, "/") || path.IsAbs(raw) {
		return "", fmt.Errorf("能力包路径 %q 不能是绝对路径", name)
	}
	clean := path.Clean(raw)
	if clean != raw {
		return "", fmt.Errorf("能力包路径 %q 不是规范形式，应写作 %q", name, clean)
	}
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("能力包路径 %q 越出包根目录", name)
	}
	for _, part := range strings.Split(clean, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("能力包路径 %q 含非法片段", name)
		}
	}
	if !utf8.ValidString(clean) {
		return "", fmt.Errorf("能力包路径不是合法 UTF-8")
	}
	// The stored column is VARCHAR(512). MySQL counts characters while this
	// cap counts bytes, so a path that passes here always fits there.
	if len(clean) > CapabilityPackagePathMaxBytes {
		return "", fmt.Errorf("能力包路径长度 %d 字节超过上限 %d", len(clean), CapabilityPackagePathMaxBytes)
	}
	return clean, nil
}

// capabilityPathTreeCollisions maps every path involved in a file/directory
// collision to one path it collides with. Import rejects the tree, and Verify
// uses the same check so a tampered manifest cannot report OK for a tree the
// materializer refuses to write.
func capabilityPathTreeCollisions(paths []string) map[string]string {
	present := make(map[string]bool, len(paths))
	for _, p := range paths {
		present[p] = true
	}
	out := make(map[string]string)
	for _, p := range paths {
		for dir := path.Dir(p); dir != "." && dir != "/"; dir = path.Dir(dir) {
			if present[dir] {
				out[dir] = p
				out[p] = dir
			}
		}
	}
	return out
}

// validateCapabilityPathTree rejects an entry that is also the directory of
// another entry. Importing both would build a manifest the materializer cannot
// write: one path is a file, the other needs it to be a directory.
func validateCapabilityPathTree(paths []string) error {
	collisions := capabilityPathTreeCollisions(paths)
	if len(collisions) == 0 {
		return nil
	}
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	for _, p := range sorted {
		if other, ok := collisions[p]; ok {
			return fmt.Errorf("能力包路径 %q 与 %q 不能同时作为条目与目录", p, other)
		}
	}
	return nil
}

// ValidateCapabilityPackagePath reports whether p is a clean relative path
// that stays inside the package root. Repo reads re-validate stored manifests
// with it so a tampered row cannot write outside the package directory.
func ValidateCapabilityPackagePath(p string) error {
	_, err := canonicalCapabilityPath(p)
	return err
}

// ValidateCapabilitySymlinkTarget checks that a relative link stays inside the package
// root once resolved from its own directory.
func ValidateCapabilitySymlinkTarget(filePath, target string) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return fmt.Errorf("符号链接 %q 缺少目标", filePath)
	}
	if len(target) > CapabilityPackagePathMaxBytes {
		return fmt.Errorf("符号链接 %q 的目标长度 %d 字节超过上限 %d", filePath, len(target), CapabilityPackagePathMaxBytes)
	}
	if strings.ContainsAny(target, "\\\x00") || strings.HasPrefix(target, "/") || path.IsAbs(target) {
		return fmt.Errorf("符号链接 %q 的目标 %q 非法", filePath, target)
	}
	resolved := path.Clean(path.Join(path.Dir(filePath), target))
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("符号链接 %q 的目标 %q 越出包根目录", filePath, target)
	}
	return nil
}

func uploadBytes(file CapabilityPackageUpload) ([]byte, error) {
	if strings.TrimSpace(file.SymlinkTarget) != "" {
		return []byte(strings.TrimSpace(file.SymlinkTarget)), nil
	}
	if strings.TrimSpace(file.ContentBase64) != "" && file.Content != "" {
		return nil, fmt.Errorf("文件不能同时声明 content 与 contentBase64")
	}
	if strings.TrimSpace(file.ContentBase64) != "" {
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(file.ContentBase64))
		if err != nil {
			return nil, fmt.Errorf("contentBase64 解码失败: %w", err)
		}
		return data, nil
	}
	return []byte(file.Content), nil
}

// BuildCapabilityPackageVersion validates an import and freezes it into a
// manifest. Every declared hash, size, mode and executable bit must match the
// payload; a declared manifest entry with no payload fails the import.
func BuildCapabilityPackageVersion(in CapabilityPackageImport, now time.Time) (CapabilityPackageVersion, map[string]CapabilityPackageFile, error) {
	pkg := in.Package
	pkg.ID = strings.TrimSpace(pkg.ID)
	if err := ValidateResourceID(pkg.ID); err != nil {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包 id: %w", err)
	}
	if strings.TrimSpace(pkg.Name) == "" {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包需要 name")
	}
	if strings.TrimSpace(pkg.Source.Provider) == "" {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包需要来源 provider")
	}
	if strings.TrimSpace(pkg.License) == "" {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包需要许可标识")
	}
	if in.Version < 1 {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包版本必须为正整数")
	}
	if len(in.Files) == 0 {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包没有文件")
	}
	if len(in.Files) > CapabilityPackageMaxFiles {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包文件数 %d 超过上限 %d", len(in.Files), CapabilityPackageMaxFiles)
	}

	files := make(map[string]CapabilityPackageFile, len(in.Files))
	lower := make(map[string]string, len(in.Files))
	var total int64
	for name, upload := range in.Files {
		clean, err := canonicalCapabilityPath(name)
		if err != nil {
			return CapabilityPackageVersion{}, nil, err
		}
		if _, dup := files[clean]; dup {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包路径 %q 重复", clean)
		}
		key := strings.ToLower(clean)
		if prev, dup := lower[key]; dup {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包路径 %q 与 %q 在大小写不敏感的文件系统上冲突", clean, prev)
		}
		lower[key] = clean
		symlink := strings.TrimSpace(upload.SymlinkTarget) != ""
		if symlink {
			if err := ValidateCapabilitySymlinkTarget(clean, upload.SymlinkTarget); err != nil {
				return CapabilityPackageVersion{}, nil, err
			}
		}
		data, err := uploadBytes(upload)
		if err != nil {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("%s: %w", clean, err)
		}
		if int64(len(data)) > CapabilityEntryMaxBytes {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包文件 %q 超过 %dMB 上限", clean, CapabilityEntryMaxBytes>>20)
		}
		total += int64(len(data))
		if total > CapabilityPackageMaxBytes {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("能力包总大小超过 %dMB 上限", CapabilityPackageMaxBytes>>20)
		}
		mode := NormalizeSkillFileMode(upload.Mode)
		link := ""
		if symlink {
			mode = 0
			link = strings.TrimSpace(upload.SymlinkTarget)
		}
		files[clean] = CapabilityPackageFile{Content: data, Mode: mode, SymlinkTarget: link}
	}

	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	if err := validateCapabilityPathTree(paths); err != nil {
		return CapabilityPackageVersion{}, nil, err
	}

	declared := make(map[string]CapabilityManifestEntry, len(in.Entries))
	for _, entry := range in.Entries {
		clean, err := canonicalCapabilityPath(entry.Path)
		if err != nil {
			return CapabilityPackageVersion{}, nil, err
		}
		if _, dup := declared[clean]; dup {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("清单条目 %q 重复", clean)
		}
		declared[clean] = entry
	}

	entries := make([]CapabilityPackageEntry, 0, len(files))
	for p, file := range files {
		decl, ok := declared[p]
		if !ok {
			decl = CapabilityManifestEntry{Path: p}
		}
		entry, err := buildCapabilityEntry(p, file, decl)
		if err != nil {
			return CapabilityPackageVersion{}, nil, err
		}
		entries = append(entries, entry)
	}
	for p := range declared {
		if _, ok := files[p]; !ok {
			return CapabilityPackageVersion{}, nil, fmt.Errorf("清单条目 %q 没有对应 payload", p)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	version := CapabilityPackageVersion{
		PackageID:        pkg.ID,
		Version:          in.Version,
		ManifestHash:     CapabilityManifestHash(entries),
		Entries:          entries,
		Dependencies:     normalizeCapabilityDependencies(in.Dependencies),
		HostRequirements: normalizeCapabilityHostRequirements(in.HostRequirements),
		CreatedAt:        now.UTC(),
		CreatedBy:        in.CreatedBy,
	}
	if declaredHash := strings.ToLower(strings.TrimSpace(in.ManifestHash)); declaredHash != "" && declaredHash != version.ManifestHash {
		return CapabilityPackageVersion{}, nil, fmt.Errorf("清单哈希不符：声明 %s，实际 %s", declaredHash, version.ManifestHash)
	}
	return version, files, nil
}

// buildCapabilityEntry merges one payload with its declaration and applies
// the never-default-to-supported rules.
func buildCapabilityEntry(p string, file CapabilityPackageFile, decl CapabilityManifestEntry) (CapabilityPackageEntry, error) {
	link := strings.TrimSpace(decl.SymlinkTarget)
	if file.SymlinkTarget != "" {
		if link != "" && link != file.SymlinkTarget {
			return CapabilityPackageEntry{}, fmt.Errorf("清单条目 %q 的符号链接目标与 payload 不符", p)
		}
		link = file.SymlinkTarget
	}
	sum := sha256.Sum256(file.Content)
	hash := hex.EncodeToString(sum[:])
	symlink := link != ""
	if symlink {
		if err := ValidateCapabilitySymlinkTarget(p, link); err != nil {
			return CapabilityPackageEntry{}, err
		}
	}
	if decl.SymlinkTarget != "" && file.SymlinkTarget == "" {
		return CapabilityPackageEntry{}, fmt.Errorf("清单条目 %q 声明为符号链接，但 payload 是普通文件", p)
	}
	if decl.SHA256 != "" && !strings.EqualFold(strings.TrimSpace(decl.SHA256), hash) {
		return CapabilityPackageEntry{}, fmt.Errorf("清单条目 %q 的 sha256 与 payload 不符", p)
	}
	if decl.Size != nil && *decl.Size != int64(len(file.Content)) {
		return CapabilityPackageEntry{}, fmt.Errorf("清单条目 %q 的 size 声明为 %d，payload 为 %d", p, *decl.Size, len(file.Content))
	}
	mode := file.Mode
	if symlink {
		mode = 0
	}
	if decl.Mode != nil {
		declaredMode := NormalizeSkillFileMode(*decl.Mode)
		if symlink {
			declaredMode = 0
		}
		if declaredMode != mode {
			return CapabilityPackageEntry{}, fmt.Errorf("清单条目 %q 的 mode 声明为 %#o，payload 为 %#o", p, declaredMode, mode)
		}
	}
	executable := mode&0o111 != 0
	if decl.Executable != nil && *decl.Executable != executable {
		return CapabilityPackageEntry{}, fmt.Errorf("清单条目 %q 的 executable 声明与 payload 不符", p)
	}

	entry := CapabilityPackageEntry{
		Path:          p,
		Size:          int64(len(file.Content)),
		SHA256:        hash,
		UnixMode:      mode,
		Executable:    executable,
		SymlinkTarget: link,
	}
	reason := strings.TrimSpace(decl.Reason)

	unknownKind := false
	declaredKind := strings.TrimSpace(decl.Kind)
	kind := CapabilityKindForPath(p)
	if declaredKind != "" {
		normalized, ok := NormalizeCapabilityKind(declaredKind)
		if ok {
			kind = normalized
		} else {
			unknownKind = true
			reason = joinCapabilityReason(reason, fmt.Sprintf("未知条目类型 %q，按 %s 处理并保持未验证", declaredKind, kind))
		}
	}
	if kind == CapabilityKindOther {
		unknownKind = true
	}
	entry.Kind = kind

	unknownEffect := false
	declaredEffect := strings.TrimSpace(decl.Effect)
	effect := CapabilityEffectForFile(p, mode, symlink)
	if declaredEffect != "" {
		normalized, ok := NormalizeCapabilityEffect(declaredEffect)
		if ok {
			effect = normalized
		} else {
			unknownEffect = true
			reason = joinCapabilityReason(reason, fmt.Sprintf("未知副作用 %q，按 %s 处理并保持未验证", declaredEffect, effect))
		}
	}
	if declaredEffect == "" && effect == CapabilityEffectNone && (kind == CapabilityKindHook || kind == CapabilityKindScript) {
		effect = CapabilityEffectProcess
	}
	entry.Effect = effect

	unknownStatus := false
	status := ""
	if declaredStatus := strings.TrimSpace(decl.Status); declaredStatus != "" {
		if normalized, ok := NormalizeCapabilityStatus(declaredStatus); ok {
			status = normalized
		} else {
			unknownStatus = true
			reason = joinCapabilityReason(reason, fmt.Sprintf("未知状态 %q，保持未验证", declaredStatus))
		}
	}
	if unknownKind || unknownEffect || unknownStatus {
		if status != CapabilityStatusBlocked {
			status = CapabilityStatusUnverified
		}
	}
	if kind == CapabilityKindOther && status != CapabilityStatusBlocked && status != CapabilityStatusNeedsApproval {
		status = CapabilityStatusUnverified
		reason = joinCapabilityReason(reason, "未识别的条目类型不能默认可用")
	}
	if status == "" {
		var defaultReason string
		status, defaultReason = defaultCapabilityStatus(effect)
		reason = joinCapabilityReason(reason, defaultReason)
	}
	entry.Status = status
	entry.Reason = reason
	return entry, nil
}

func joinCapabilityReason(existing, next string) string {
	existing = strings.TrimSpace(existing)
	next = strings.TrimSpace(next)
	switch {
	case existing == "":
		return next
	case next == "":
		return existing
	default:
		return existing + "；" + next
	}
}

func normalizeCapabilityDependencies(in []CapabilityDependency) []CapabilityDependency {
	if len(in) == 0 {
		return nil
	}
	out := make([]CapabilityDependency, 0, len(in))
	for _, dep := range in {
		dep.Name = strings.TrimSpace(dep.Name)
		dep.Kind = strings.ToLower(strings.TrimSpace(dep.Kind))
		dep.Version = strings.TrimSpace(dep.Version)
		dep.Reason = strings.TrimSpace(dep.Reason)
		if dep.Name == "" {
			continue
		}
		switch dep.Kind {
		case "tool", "package", "model", "skill":
		default:
			dep.Kind = "other"
		}
		if status, ok := NormalizeCapabilityStatus(dep.Status); ok {
			dep.Status = status
		} else {
			dep.Status = CapabilityStatusUnverified
			dep.Reason = joinCapabilityReason(dep.Reason, "依赖未声明有效状态")
		}
		out = append(out, dep)
	}
	return out
}

func normalizeCapabilityHostRequirements(in []CapabilityHostRequirement) []CapabilityHostRequirement {
	if len(in) == 0 {
		return nil
	}
	out := make([]CapabilityHostRequirement, 0, len(in))
	for _, req := range in {
		req.Name = strings.TrimSpace(req.Name)
		req.Value = strings.TrimSpace(req.Value)
		if req.Name == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(req.Kind)) {
		case "os", "arch", "cli", "env":
			req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
		case "tool":
			req.Kind = "tool"
		default:
			req.Kind = "other"
		}
		out = append(out, req)
	}
	return out
}

// VerifyCapabilityPackage re-hashes the payload against the frozen manifest.
// A missing file, a byte change, a mode change or a stale manifest hash makes
// the report not OK; nothing is skipped silently.
func VerifyCapabilityPackage(version CapabilityPackageVersion, files map[string]CapabilityPackageFile) CapabilityIntegrityReport {
	report := CapabilityIntegrityReport{
		PackageID:    version.PackageID,
		Version:      version.Version,
		ManifestHash: version.ManifestHash,
		ComputedHash: CapabilityManifestHash(version.Entries),
		CheckedAt:    time.Now().UTC(),
	}
	report.ManifestMatch = strings.EqualFold(report.ComputedHash, version.ManifestHash)
	entryPaths := make([]string, 0, len(version.Entries))
	for _, entry := range version.Entries {
		entryPaths = append(entryPaths, entry.Path)
	}
	collisions := capabilityPathTreeCollisions(entryPaths)
	seen := make(map[string]bool, len(files))
	for _, entry := range version.Entries {
		check := CapabilityEntryCheck{
			Path:           entry.Path,
			Status:         entry.Status,
			Reason:         entry.Reason,
			ExpectedSize:   entry.Size,
			ExpectedSHA256: entry.SHA256,
			ExpectedMode:   entry.UnixMode,
		}
		check.PathOK = ValidateCapabilityPackagePath(entry.Path) == nil
		if other, ok := collisions[entry.Path]; ok {
			check.PathOK = false
			check.Reason = joinCapabilityReason(check.Reason, fmt.Sprintf("与条目 %q 构成文件与目录冲突", other))
		}
		linkOK := true
		if entry.SymlinkTarget != "" {
			if err := ValidateCapabilitySymlinkTarget(entry.Path, entry.SymlinkTarget); err != nil {
				linkOK = false
				check.Reason = joinCapabilityReason(check.Reason, err.Error())
			}
		}
		file, ok := files[entry.Path]
		check.Present = ok
		if ok {
			seen[entry.Path] = true
			sum := sha256.Sum256(file.Content)
			check.SHA256 = hex.EncodeToString(sum[:])
			check.Size = int64(len(file.Content))
			check.UnixMode = NormalizeSkillFileMode(file.Mode)
			if entry.SymlinkTarget != "" {
				check.UnixMode = 0
				check.ExpectedMode = 0
			}
			check.SizeOK = check.Size == entry.Size
			check.HashOK = strings.EqualFold(check.SHA256, entry.SHA256)
			check.ModeOK = check.UnixMode == entry.UnixMode
		}
		if !check.PathOK || !linkOK {
			report.Mismatched++
		} else if !ok {
			report.Missing++
		} else if !check.SizeOK || !check.HashOK || !check.ModeOK {
			report.Mismatched++
		}
		report.Entries = append(report.Entries, check)
	}
	for p := range files {
		if !seen[p] {
			report.Unexpected = append(report.Unexpected, p)
		}
	}
	sort.Strings(report.Unexpected)
	report.OK = report.ManifestMatch && report.Missing == 0 && report.Mismatched == 0 && len(report.Unexpected) == 0
	return report
}

// CapabilityPackageExportFile is one stored file as the read API returns it.
type CapabilityPackageExportFile struct {
	ContentBase64 string `json:"contentBase64"`
	Mode          uint32 `json:"mode"`
	SymlinkTarget string `json:"symlinkTarget,omitempty"`
	SHA256        string `json:"sha256"`
	Size          int64  `json:"size"`
}

// ExportCapabilityPackage renders the full payload for byte-for-byte
// round-trip checks. Symlink targets are both content and metadata so a
// caller can rebuild the tree exactly.
func ExportCapabilityPackage(version CapabilityPackageVersion, files map[string]CapabilityPackageFile) map[string]CapabilityPackageExportFile {
	out := make(map[string]CapabilityPackageExportFile, len(files))
	for _, entry := range version.Entries {
		file, ok := files[entry.Path]
		if !ok {
			continue
		}
		out[entry.Path] = CapabilityPackageExportFile{
			ContentBase64: base64.StdEncoding.EncodeToString(file.Content),
			Mode:          NormalizeSkillFileMode(file.Mode),
			SymlinkTarget: entry.SymlinkTarget,
			SHA256:        entry.SHA256,
			Size:          entry.Size,
		}
	}
	return out
}

// CapabilityPackageEntryCounts summarises statuses for list responses without
// loading the manifest bodies.
func CapabilityPackageEntryCounts(entries []CapabilityPackageEntry) map[string]int {
	counts := map[string]int{
		CapabilityStatusSupported: 0, CapabilityStatusBlocked: 0,
		CapabilityStatusNeedsApproval: 0, CapabilityStatusUnverified: 0,
	}
	for _, entry := range entries {
		counts[entry.Status]++
	}
	return counts
}

// CapabilityPackageVersionLabel renders package@version for logs and errors.
func CapabilityPackageVersionLabel(packageID string, version int) string {
	return packageID + "@" + strconv.Itoa(version)
}
