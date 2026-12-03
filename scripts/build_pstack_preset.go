//go:build ignore

// Build the default pstack preset release from a checked-out pstack plugin.
//
//	go run scripts/build_pstack_preset.go \
//	  -src /path/to/pstack-claude/plugins/pstack \
//	  -out deploy/presets/v2 \
//	  -commit b9ad502
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agentflow/internal/domain"
)

func main() {
	src := flag.String("src", os.Getenv("PSTACK_SRC"), "pstack plugin source directory")
	out := flag.String("out", "deploy/presets/v2", "release output directory")
	commit := flag.String("commit", os.Getenv("PSTACK_COMMIT"), "pstack upstream commit")
	flag.Parse()
	if strings.TrimSpace(*src) == "" || strings.TrimSpace(*commit) == "" {
		fmt.Fprintln(os.Stderr, "-src and -commit are required")
		os.Exit(1)
	}
	if err := os.RemoveAll(*out); err != nil {
		fail(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}

	type built struct {
		ref     domain.PresetPackageFileRef
		entry   domain.CapabilityPackageEntry
		content []byte
	}
	var files []built
	err := filepath.WalkDir(*src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(*src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink %s is not supported by this generator", rel)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := uint32(info.Mode().Perm())
		sum := sha256.Sum256(content)
		hash := hex.EncodeToString(sum[:])
		slashed := filepath.ToSlash(rel)
		exec := mode&0o111 != 0
		size := int64(len(content))
		files = append(files, built{
			ref: domain.PresetPackageFileRef{Path: slashed, SHA256: hash, Size: size, Mode: mode},
			entry: domain.CapabilityPackageEntry{
				Path: slashed, SHA256: hash, Size: size, UnixMode: mode, Executable: exec,
			},
			content: content,
		})
		return nil
	})
	if err != nil {
		fail(err)
	}
	if len(files) == 0 {
		fail(fmt.Errorf("source %s has no files", *src))
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ref.Path < files[j].ref.Path })
	entries := make([]domain.CapabilityPackageEntry, 0, len(files))
	refs := make([]domain.PresetPackageFileRef, 0, len(files))
	for _, file := range files {
		target := filepath.Join(*out, filepath.FromSlash(file.ref.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(target, file.content, os.FileMode(file.ref.Mode)); err != nil {
			fail(err)
		}
		if err := os.Chmod(target, os.FileMode(file.ref.Mode)); err != nil {
			fail(err)
		}
		entries = append(entries, file.entry)
		refs = append(refs, file.ref)
	}
	manifestHash := domain.CapabilityManifestHash(entries)
	manifest := domain.PresetReleaseManifest{
		Release: "v2",
		Version: 2,
		Upstream: domain.CapabilityPackageSource{
			Provider: "pstack", Repo: "github.com/michael-denyer/pstack-claude", Commit: strings.TrimSpace(*commit),
		},
		Packages: []domain.PresetPackageManifest{{
			PackageID:    "pstack",
			Version:      1,
			ManifestHash: manifestHash,
			Package: domain.PresetPackageMetadata{
				Name:        "pstack",
				Description: "Default pstack workflow, skills and subagents for OpenCode.",
				License:     "MIT",
				Shared:      true,
			},
			Files: refs,
		}},
		TemplateIDs: []string{"preset-small-change", "preset-complex-requirement", "preset-high-risk-change"},
		RoleIDs:     []string{"preset-role-spec", "preset-role-design", "preset-role-implement", "preset-role-test", "preset-role-review", "preset-role-risk"},
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		fail(err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(*out, "manifest.json"), raw, 0o644); err != nil {
		fail(err)
	}
	sum := sha256.Sum256(raw)
	sidecar := hex.EncodeToString(sum[:]) + "\n"
	if err := os.WriteFile(filepath.Join(*out, "manifest.sha256"), []byte(sidecar), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("pstack preset v2: %d files, package hash %s, manifest %s\n", len(files), manifestHash, sidecar[:64])
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
