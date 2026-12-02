package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

// capabilityBenchFixture is a deterministic anonymous package: 60 text files
// plus one executable script, about 1 MiB in total.
func capabilityBenchFixture(b *testing.B) (domain.CapabilityPackageVersion, map[string]domain.CapabilityPackageFile) {
	b.Helper()
	files := map[string]domain.CapabilityPackageUpload{}
	line := strings.Repeat("reference material for a warm capability package start\n", 16)
	for i := 0; i < 20; i++ {
		files[fmt.Sprintf("skills/skill-%02d/SKILL.md", i)] = domain.CapabilityPackageUpload{Content: fmt.Sprintf("# skill %02d\n\n%s", i, line)}
		files[fmt.Sprintf("skills/skill-%02d/references/nodes.md", i)] = domain.CapabilityPackageUpload{Content: "# nodes\n" + line}
		files[fmt.Sprintf("skills/skill-%02d/references/edges.md", i)] = domain.CapabilityPackageUpload{Content: "# edges\n" + line}
	}
	files["scripts/run.sh"] = domain.CapabilityPackageUpload{Content: "#!/bin/sh\necho fixture\n", Mode: 0o755}
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: "bench-package", Name: "benchmark package",
			Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
		},
		Version: 1,
		Files:   files,
	}
	version, payloads, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		b.Fatal(err)
	}
	return version, payloads
}

func legacySkillFixture(b *testing.B) ([]domain.SkillDefinition, map[string]map[string][]byte) {
	b.Helper()
	line := strings.Repeat("reference material for a warm capability package start\n", 16)
	skills := make([]domain.SkillDefinition, 0, 20)
	binary := map[string]map[string][]byte{}
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("skill-%02d", i)
		skills = append(skills, domain.SkillDefinition{
			ID: id, Name: id, Content: fmt.Sprintf("# skill %02d\n\n%s", i, line),
			Files: map[string]string{
				"references/nodes.md": "# nodes\n" + line,
				"references/edges.md": "# edges\n" + line,
			},
			FileRefs: []domain.SkillFileRef{{Path: "scripts/run.sh", Mode: 0o755, Size: 26}},
		})
		binary[id] = map[string][]byte{"scripts/run.sh": []byte("#!/bin/sh\necho fixture\n")}
	}
	return skills, binary
}

func reportLatencies(b *testing.B, durations []time.Duration) {
	b.Helper()
	if len(durations) == 0 {
		return
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50 := durations[len(durations)/2]
	p95 := durations[(len(durations)*95)/100]
	if p95 < p50 {
		p95 = p50
	}
	b.ReportMetric(float64(p50.Microseconds())/1000, "p50-ms")
	b.ReportMetric(float64(p95.Microseconds())/1000, "p95-ms")
}

// BenchmarkCapabilityPackageMaterializeWarm measures the strict warm-start
// path: verify every byte, then replace the tree.
func BenchmarkCapabilityPackageMaterializeWarm(b *testing.B) {
	version, files := capabilityBenchFixture(b)
	if err := os.MkdirAll(filepath.Join(b.TempDir(), "unused"), 0o755); err != nil {
		b.Fatal(err)
	}
	dir := filepath.Join(b.TempDir(), "package")
	durations := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		if err := MaterializeCapabilityPackage(dir, version, files); err != nil {
			b.Fatal(err)
		}
		durations = append(durations, time.Since(start))
	}
	b.StopTimer()
	reportLatencies(b, durations)
}

// BenchmarkLegacySkillTreeWarm is the baseline the current warm start pays
// for the same 61 files through WriteSkillTree.
func BenchmarkLegacySkillTreeWarm(b *testing.B) {
	skills, binary := legacySkillFixture(b)
	dir := filepath.Join(b.TempDir(), "skills")
	durations := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		if _, err := WriteSkillTree(dir, skills, binary); err != nil {
			b.Fatal(err)
		}
		durations = append(durations, time.Since(start))
	}
	b.StopTimer()
	reportLatencies(b, durations)
}
