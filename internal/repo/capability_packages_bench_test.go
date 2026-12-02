package repo

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

// BenchmarkCapabilityPackageImport measures one full version import (manifest
// insert + 61 file rows) against the test sqlite store. MySQL write latency is
// not represented here.
func BenchmarkCapabilityPackageImport(b *testing.B) {
	line := strings.Repeat("reference material for a warm capability package start\n", 16)
	files := map[string]domain.CapabilityPackageUpload{"scripts/run.sh": {Content: "#!/bin/sh\necho fixture\n", Mode: 0o755}}
	for i := 0; i < 20; i++ {
		files[fmt.Sprintf("skills/skill-%02d/SKILL.md", i)] = domain.CapabilityPackageUpload{Content: fmt.Sprintf("# skill %02d\n\n%s", i, line)}
		files[fmt.Sprintf("skills/skill-%02d/references/nodes.md", i)] = domain.CapabilityPackageUpload{Content: "# nodes\n" + line}
		files[fmt.Sprintf("skills/skill-%02d/references/edges.md", i)] = domain.CapabilityPackageUpload{Content: "# edges\n" + line}
	}
	st, err := OpenTest()
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(st.Close)
	durations := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		in := domain.CapabilityPackageImport{
			Package: domain.CapabilityPackage{
				ID: "bench-import", Name: "bench import",
				Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
			},
			Version: i + 1,
			Files:   files,
		}
		version, payloads, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
		if err != nil {
			b.Fatal(err)
		}
		in.Package.LatestVersion = version.Version
		start := time.Now()
		if err := st.ImportCapabilityPackage(in.Package, version, payloads); err != nil {
			b.Fatal(err)
		}
		durations = append(durations, time.Since(start))
	}
	b.StopTimer()
	if len(durations) > 0 {
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p50 := durations[len(durations)/2]
		p95 := durations[(len(durations)*95)/100]
		if p95 < p50 {
			p95 = p50
		}
		b.ReportMetric(float64(p50.Microseconds())/1000, "p50-ms")
		b.ReportMetric(float64(p95.Microseconds())/1000, "p95-ms")
	}
}
