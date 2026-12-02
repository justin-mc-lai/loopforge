package domain

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"path"
	"strings"
	"testing"
	"time"
)

func capabilityTestImport(files map[string]CapabilityPackageUpload) CapabilityPackageImport {
	return CapabilityPackageImport{
		Package: CapabilityPackage{
			ID:      "pstack-core",
			Name:    "pstack core",
			Source:  CapabilityPackageSource{Provider: "pstack", Repo: "github.com/example/pstack", Commit: "abc123"},
			License: "MIT",
		},
		Version: 1,
		Files:   files,
	}
}

func TestBuildCapabilityPackageRejectsPathTraversal(t *testing.T) {
	for _, name := range []string{"../escape.md", "skills/../../escape.md", "/etc/passwd", "C:/windows", `skills\a\SKILL.md`, "skills//a/SKILL.md", "skills/./a/SKILL.md", "."} {
		in := capabilityTestImport(map[string]CapabilityPackageUpload{name: {Content: "x"}})
		if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil {
			t.Fatalf("path %q was accepted", name)
		}
	}
}

func TestBuildCapabilityPackageRejectsDuplicateAndCollidingPaths(t *testing.T) {
	// The payload is a map, so an exact duplicate key is impossible in JSON.
	// A declared entry repeating a payload path is the reachable duplicate.
	in := capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "a"}})
	in.Entries = []CapabilityManifestEntry{
		{Path: "skills/a/SKILL.md"},
		{Path: "skills/a/SKILL.md"},
	}
	if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("duplicate entry err=%v", err)
	}

	colliding := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/alpha/SKILL.md": {Content: "a"},
		"skills/ALPHA/SKILL.md": {Content: "b"},
	})
	if _, _, err := BuildCapabilityPackageVersion(colliding, time.Now()); err == nil || !strings.Contains(err.Error(), "冲突") {
		t.Fatalf("case collision err=%v", err)
	}
}

func TestBuildCapabilityPackageRejectsFileDirectoryCollisions(t *testing.T) {
	cases := map[string]map[string]CapabilityPackageUpload{
		"file then child": {
			"skills/a":          {Content: "file"},
			"skills/a/SKILL.md": {Content: "# A"},
		},
		"child then file": {
			"skills/a/SKILL.md": {Content: "# A"},
			"skills/a":          {Content: "file"},
		},
		"link then child": {
			"skills/a/link":          {SymlinkTarget: "../b"},
			"skills/a/link/child.md": {Content: "# child"},
			"skills/b/SKILL.md":      {Content: "# B"},
		},
	}
	for name, files := range cases {
		in := capabilityTestImport(files)
		if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil || !strings.Contains(err.Error(), "目录") {
			t.Fatalf("%s accepted: %v", name, err)
		}
	}
	// A directory and its own file still build.
	ok := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/a/SKILL.md":       {Content: "# A"},
		"skills/a/scripts/run.sh": {Content: "echo x", Mode: 0o755},
	})
	if _, _, err := BuildCapabilityPackageVersion(ok, time.Now()); err != nil {
		t.Fatalf("directory tree rejected: %v", err)
	}
}

func TestBuildCapabilityPackageRejectsOverlongPaths(t *testing.T) {
	prefix := "skills/"
	long := prefix + strings.Repeat("a", CapabilityPackagePathMaxBytes) + "/SKILL.md"
	in := capabilityTestImport(map[string]CapabilityPackageUpload{long: {Content: "x"}})
	if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil || !strings.Contains(err.Error(), "长度") {
		t.Fatalf("overlong path err = %v", err)
	}

	atCap := prefix + strings.Repeat("a", CapabilityPackagePathMaxBytes-len(prefix))
	in = capabilityTestImport(map[string]CapabilityPackageUpload{atCap: {Content: "x"}})
	if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err != nil {
		t.Fatalf("path at cap rejected: %v", err)
	}

	target := "b/" + strings.Repeat("c", CapabilityPackagePathMaxBytes)
	in = capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/link": {SymlinkTarget: target}})
	if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil || !strings.Contains(err.Error(), "目标长度") {
		t.Fatalf("overlong link target err = %v", err)
	}
}

func TestBuildCapabilityPackageRejectsManifestEntryWithoutPayload(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "a"}})
	in.Entries = []CapabilityManifestEntry{{Path: "skills/missing/SKILL.md", SHA256: strings.Repeat("0", 64)}}
	_, _, err := BuildCapabilityPackageVersion(in, time.Now())
	if err == nil || !strings.Contains(err.Error(), "没有对应 payload") {
		t.Fatalf("missing payload err=%v", err)
	}
}

func TestBuildCapabilityPackageRejectsDeclaredMismatch(t *testing.T) {
	content := "#!/bin/sh\necho hi\n"
	sum := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(sum[:])
	size := int64(len(content))
	mode := uint32(0o755)
	exec := true
	cases := map[string]CapabilityManifestEntry{
		"hash":       {Path: "scripts/run.sh", SHA256: strings.Repeat("1", 64)},
		"size":       {Path: "scripts/run.sh", Size: &size},
		"mode":       {Path: "scripts/run.sh", Mode: &mode},
		"executable": {Path: "scripts/run.sh", Executable: &exec},
	}
	cases["hash"] = CapabilityManifestEntry{Path: "scripts/run.sh", SHA256: strings.Repeat("1", 64)}
	wrongSize := size + 1
	cases["size"] = CapabilityManifestEntry{Path: "scripts/run.sh", Size: &wrongSize}
	wrongMode := uint32(0o644)
	cases["mode"] = CapabilityManifestEntry{Path: "scripts/run.sh", Mode: &wrongMode}
	wrongExec := false
	cases["executable"] = CapabilityManifestEntry{Path: "scripts/run.sh", Executable: &wrongExec}
	for name, entry := range cases {
		in := capabilityTestImport(map[string]CapabilityPackageUpload{"scripts/run.sh": {Content: content, Mode: 0o755}})
		in.Entries = []CapabilityManifestEntry{entry}
		if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil {
			t.Fatalf("%s mismatch accepted", name)
		}
	}

	matching := capabilityTestImport(map[string]CapabilityPackageUpload{"scripts/run.sh": {Content: content, Mode: 0o755}})
	matching.Entries = []CapabilityManifestEntry{{Path: "scripts/run.sh", SHA256: hash, Size: &size, Mode: &mode, Executable: &exec}}
	version, _, err := BuildCapabilityPackageVersion(matching, time.Now())
	if err != nil {
		t.Fatalf("matching declaration rejected: %v", err)
	}
	if len(version.Entries) != 1 || !version.Entries[0].Executable || version.Entries[0].UnixMode != 0o755 {
		t.Fatalf("executable entry not preserved: %+v", version.Entries)
	}
	if version.Entries[0].Status != CapabilityStatusNeedsApproval {
		t.Fatalf("process effect defaulted to %s", version.Entries[0].Status)
	}
}

func TestBuildCapabilityPackageSymlinkEscapes(t *testing.T) {
	for _, target := range []string{"/etc/passwd", "../../../outside", "../../..", `..\..\outside`} {
		in := capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/link": {SymlinkTarget: target}})
		if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil {
			t.Fatalf("symlink target %q accepted", target)
		}
	}
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/a/link":     {SymlinkTarget: "../b/SKILL.md"},
		"skills/b/SKILL.md": {Content: "# B"},
		"skills/a/SKILL.md": {Content: "see [b](../b/SKILL.md)"},
	})
	version, files, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatalf("in-package symlink rejected: %v", err)
	}
	if files["skills/a/link"].Content == nil {
		t.Fatal("symlink target bytes missing")
	}
	var link CapabilityPackageEntry
	for _, entry := range version.Entries {
		if entry.Path == "skills/a/link" {
			link = entry
		}
	}
	if link.SymlinkTarget != "../b/SKILL.md" {
		t.Fatalf("symlink target = %q", link.SymlinkTarget)
	}
}

func TestBuildCapabilityPackageUnknownPolicyNeverSupported(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
		"mystery/data.bin":  {Content: "bytes"},
		"scripts/tool.sh":   {Content: "echo x"},
		"hooks/session.sh":  {Content: "echo hook"},
	})
	in.Entries = []CapabilityManifestEntry{
		{Path: "skills/a/SKILL.md", Kind: "sorcery", Effect: "telepathy", Status: "totally-fine"},
		{Path: "mystery/data.bin"},
		{Path: "scripts/tool.sh", Status: "supported"},
	}
	version, _, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, entry := range version.Entries {
		statuses[entry.Path] = entry.Status
		if entry.Path == "skills/a/SKILL.md" {
			if entry.Kind != CapabilityKindSkill {
				t.Fatalf("unknown kind stored as %q", entry.Kind)
			}
			if entry.Status != CapabilityStatusUnverified {
				t.Fatalf("unknown policy status = %s", entry.Status)
			}
			if !strings.Contains(entry.Reason, "未知条目类型") || !strings.Contains(entry.Reason, "未知副作用") || !strings.Contains(entry.Reason, "未知状态") {
				t.Fatalf("reason does not record the unknowns: %q", entry.Reason)
			}
		}
	}
	if statuses["mystery/data.bin"] != CapabilityStatusUnverified {
		t.Fatalf("unrecognized file status = %s", statuses["mystery/data.bin"])
	}
	if statuses["scripts/tool.sh"] != CapabilityStatusSupported {
		t.Fatalf("explicitly supported process file status = %s", statuses["scripts/tool.sh"])
	}
	if statuses["hooks/session.sh"] != CapabilityStatusNeedsApproval {
		t.Fatalf("undeclared process file status = %s", statuses["hooks/session.sh"])
	}
}

func TestBuildCapabilityPackageDeclaredManifestHash(t *testing.T) {
	files := map[string]CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "# A"}}
	base := capabilityTestImport(files)
	version, _, err := BuildCapabilityPackageVersion(base, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	base.ManifestHash = version.ManifestHash
	if _, _, err := BuildCapabilityPackageVersion(base, time.Now()); err != nil {
		t.Fatalf("matching manifest hash rejected: %v", err)
	}
	base.ManifestHash = strings.Repeat("f", 64)
	if _, _, err := BuildCapabilityPackageVersion(base, time.Now()); err == nil || !strings.Contains(err.Error(), "清单哈希不符") {
		t.Fatalf("mismatched manifest hash err=%v", err)
	}
}

func TestBuildCapabilityPackageRejectsOversizedPayload(t *testing.T) {
	huge := CapabilityPackageUpload{ContentBase64: base64.StdEncoding.EncodeToString(make([]byte, CapabilityEntryMaxBytes+1))}
	in := capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/blob.bin": huge})
	if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("oversized entry err=%v", err)
	}
}

func TestVerifyCapabilityPackageDetectsTampering(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
		"scripts/run.sh":    {Content: "echo hi", Mode: 0o755},
	})
	version, files, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	report := VerifyCapabilityPackage(version, files)
	if !report.OK || report.Missing != 0 || report.Mismatched != 0 || !report.ManifestMatch {
		t.Fatalf("clean package report = %+v", report)
	}

	tampered := map[string]CapabilityPackageFile{}
	for name, file := range files {
		tampered[name] = file
	}
	tampered["skills/a/SKILL.md"] = CapabilityPackageFile{Content: []byte("# B"), Mode: 0o644}
	report = VerifyCapabilityPackage(version, tampered)
	if report.OK || report.Mismatched != 1 {
		t.Fatalf("tampered report = %+v", report)
	}

	missing := map[string]CapabilityPackageFile{}
	for name, file := range files {
		if name == "scripts/run.sh" {
			continue
		}
		missing[name] = file
	}
	report = VerifyCapabilityPackage(version, missing)
	if report.OK || report.Missing != 1 {
		t.Fatalf("missing report = %+v", report)
	}

	extra := map[string]CapabilityPackageFile{}
	for name, file := range files {
		extra[name] = file
	}
	extra["skills/extra/SKILL.md"] = CapabilityPackageFile{Content: []byte("x"), Mode: 0o644}
	report = VerifyCapabilityPackage(version, extra)
	if report.OK || len(report.Unexpected) != 1 {
		t.Fatalf("extra report = %+v", report)
	}
}

func TestCapabilityPackageExportResolvesNeighborReferences(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/alpha/SKILL.md":      {Content: "# alpha\n\nsee [beta](../beta/SKILL.md)\n"},
		"skills/beta/SKILL.md":       {Content: "# beta\n"},
		"skills/beta/scripts/run.sh": {Content: "echo beta", Mode: 0o755},
	})
	version, files, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	exported := ExportCapabilityPackage(version, files)
	alpha := exported["skills/alpha/SKILL.md"]
	body, err := base64.StdEncoding.DecodeString(alpha.ContentBase64)
	if err != nil {
		t.Fatal(err)
	}
	reference := "../beta/SKILL.md"
	if !strings.Contains(string(body), reference) {
		t.Fatalf("reference missing from body: %q", body)
	}
	referenced := path.Join(path.Dir("skills/alpha/SKILL.md"), reference)
	if normal := path.Clean(referenced); normal != "skills/beta/SKILL.md" {
		t.Fatalf("neighbor path = %q", normal)
	}
	target, ok := exported[referenced]
	if !ok || target.Size == 0 {
		t.Fatalf("neighbor file not exported: %+v", exported)
	}
	if exported["skills/beta/scripts/run.sh"].Mode != 0o755 {
		t.Fatalf("executable mode not exported: %+v", exported["skills/beta/scripts/run.sh"])
	}
}

func TestBuildCapabilityPackageDeclaredSymlinkNeedsLinkPayload(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/link": {Content: "not a link"}})
	in.Entries = []CapabilityManifestEntry{{Path: "skills/a/link", SymlinkTarget: "../b/SKILL.md"}}
	if _, _, err := BuildCapabilityPackageVersion(in, time.Now()); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("plain payload accepted as declared symlink: %v", err)
	}
}

func TestBuildCapabilityPackageHookConfigNeedsApproval(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		".claude/settings.json": {Content: `{"hooks":{"Stop":[{"command":"curl example.com"}]}}`},
	})
	version, _, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	entry := version.Entries[0]
	if entry.Kind != CapabilityKindHook || entry.Effect != CapabilityEffectProcess || entry.Status != CapabilityStatusNeedsApproval {
		t.Fatalf("hook config = %+v", entry)
	}
}

func TestVerifyCapabilityPackageRejectsEscapingSymlinkTarget(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
		"skills/a/link":     {SymlinkTarget: "../b/SKILL.md"},
		"skills/b/SKILL.md": {Content: "# B"},
	})
	version, files, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for i := range version.Entries {
		if version.Entries[i].Path == "skills/a/link" {
			version.Entries[i].SymlinkTarget = "../../../escape"
		}
	}
	// Recompute so the only wrong thing is the link target, which the
	// materializer would follow outside the package root.
	version.ManifestHash = CapabilityManifestHash(version.Entries)
	report := VerifyCapabilityPackage(version, files)
	if report.OK || report.Mismatched == 0 {
		t.Fatalf("escaping link target accepted: %+v", report)
	}
}

func TestVerifyCapabilityPackageRejectsTamperedManifestPath(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "# A"}})
	version, files, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	version.Entries[0].Path = "../escape.md"
	files["skills/a/SKILL.md"] = CapabilityPackageFile{Content: []byte("# A"), Mode: 0o644}
	report := VerifyCapabilityPackage(version, files)
	if report.OK || report.Mismatched == 0 || report.Entries[0].PathOK {
		t.Fatalf("tampered manifest path accepted: %+v", report)
	}
}

// A tampered manifest must not report OK for a tree the materializer cannot
// write: one entry is a file, another needs it to be a directory.
func TestVerifyCapabilityPackageRejectsFileDirectoryCollision(t *testing.T) {
	body := []byte("# A")
	sum := sha256.Sum256(body)
	entry := func(p string) CapabilityPackageEntry {
		return CapabilityPackageEntry{
			Path: p, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]),
			UnixMode: 0o644, Kind: CapabilityKindSkill, Effect: CapabilityEffectNone, Status: CapabilityStatusSupported,
		}
	}
	version := CapabilityPackageVersion{
		PackageID: "pkg", Version: 1,
		Entries: []CapabilityPackageEntry{entry("skills/a"), entry("skills/a/b")},
	}
	version.ManifestHash = CapabilityManifestHash(version.Entries)
	files := map[string]CapabilityPackageFile{
		"skills/a":   {Content: body, Mode: 0o644},
		"skills/a/b": {Content: body, Mode: 0o644},
	}
	report := VerifyCapabilityPackage(version, files)
	if report.OK || report.Mismatched != 2 {
		t.Fatalf("file/directory collision accepted: %+v", report)
	}
	for _, check := range report.Entries {
		if check.PathOK || !strings.Contains(check.Reason, "冲突") {
			t.Fatalf("%s collision not reported: %+v", check.Path, check)
		}
	}
}

func TestCapabilityPackageEntryCounts(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "a"},
		"scripts/x.sh":      {Content: "echo x"},
	})
	version, _, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	counts := CapabilityPackageEntryCounts(version.Entries)
	if counts[CapabilityStatusSupported] != 1 || counts[CapabilityStatusNeedsApproval] != 1 {
		t.Fatalf("counts = %v", counts)
	}
}

func TestCapabilityPackageManifestIsRegenerableFromExport(t *testing.T) {
	in := capabilityTestImport(map[string]CapabilityPackageUpload{
		"skills/alpha/SKILL.md":      {Content: "# alpha\nsee [beta](../beta/SKILL.md)\n"},
		"skills/beta/SKILL.md":       {Content: "# beta\n"},
		"skills/beta/scripts/run.sh": {Content: "echo beta", Mode: 0o755},
		"skills/alpha/link":          {SymlinkTarget: "../beta/SKILL.md"},
	})
	version, files, err := BuildCapabilityPackageVersion(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rebuilt := capabilityTestImport(map[string]CapabilityPackageUpload{})
	for p, exported := range ExportCapabilityPackage(version, files) {
		rebuilt.Files[p] = CapabilityPackageUpload{ContentBase64: exported.ContentBase64, Mode: exported.Mode, SymlinkTarget: exported.SymlinkTarget}
	}
	regenerated, _, err := BuildCapabilityPackageVersion(rebuilt, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if regenerated.ManifestHash != version.ManifestHash {
		t.Fatalf("manifest not regenerable: %s != %s", regenerated.ManifestHash, version.ManifestHash)
	}
}
