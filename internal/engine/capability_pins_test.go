package engine

import (
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func putCapabilityPackage(t *testing.T, st *repo.Store, version int, content string) domain.CapabilityPackageVersion {
	t.Helper()
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: "run-pin-package", Name: "run pin package", Shared: true,
			Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
		},
		Version: version,
		Files:   map[string]domain.CapabilityPackageUpload{"skills/run/SKILL.md": {Content: content}},
	}
	built, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	in.Package.LatestVersion = version
	if err := st.ImportCapabilityPackage(in.Package, built, files); err != nil {
		t.Fatal(err)
	}
	return built
}

func TestRunPinsFreezeCapabilityPackageVersion(t *testing.T) {
	e, st := cvEEngine(t)
	e.executeRuns = false
	v1 := putCapabilityPackage(t, st, 1, "# v1")
	agent := domain.AgentDefinition{
		ID: "pin-agent", Name: "pin agent", ProjectID: "platform", ExecutorID: "mock",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: v1.PackageID, Version: 1},
	}
	if err := st.PutAgent(agent); err != nil {
		t.Fatal(err)
	}
	wf := domain.WorkflowDefinition{
		ID: "pin-workflow", Name: "pin workflow", ProjectID: "platform", SandboxProfileID: "test-native",
		Nodes: []domain.WorkflowNode{{ID: "work", Name: "work", Type: "agent", AgentID: agent.ID, ExecutorID: "mock", MaxAttempts: 1}},
	}
	if err := st.PutWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	run, err := e.Start(wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	pin := capabilityPin(t, st.RunAssetPins(run.ID))
	if pin.Version != 1 || pin.Hash != v1.ManifestHash {
		t.Fatalf("run pin = %+v want version 1 hash %s", pin, v1.ManifestHash)
	}

	// Bump the package and move the role to v2: the started run must keep v1.
	v2 := putCapabilityPackage(t, st, 2, "# v2")
	agent.CapabilityPackage = &domain.AgentCapabilityPackage{ID: v2.PackageID, Version: 2}
	if err := st.PutAgent(agent); err != nil {
		t.Fatal(err)
	}
	pin = capabilityPin(t, st.RunAssetPins(run.ID))
	if pin.Version != 1 || pin.Hash != v1.ManifestHash {
		t.Fatalf("started run pin changed to %+v", pin)
	}
	storedV1, ok := st.CapabilityPackageVersion(pin.AssetID, pin.Version)
	if !ok || storedV1.ManifestHash != pin.Hash || storedV1.Entries[0].SHA256 == "" {
		t.Fatalf("pinned version no longer resolves: %+v ok=%v", storedV1, ok)
	}
	latest, _ := st.LatestCapabilityPackageVersion(v2.PackageID)
	if latest.Version != 2 {
		t.Fatalf("latest = %+v", latest)
	}

	second, err := e.Start(wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if pin := capabilityPin(t, st.RunAssetPins(second.ID)); pin.Version != 2 || pin.Hash != v2.ManifestHash {
		t.Fatalf("second run pin = %+v", pin)
	}
}

// One run may use two roles that pin different versions of the same package.
// Both pins must survive: the pin key includes the version, so INSERT IGNORE
// cannot keep only the first.
func TestRunPinsRecordTwoVersionsOfOnePackage(t *testing.T) {
	e, st := cvEEngine(t)
	e.executeRuns = false
	v1 := putCapabilityPackage(t, st, 1, "# v1")
	v2 := putCapabilityPackage(t, st, 2, "# v2")
	first := domain.AgentDefinition{
		ID: "pin-v1-agent", Name: "pin v1 agent", ProjectID: "platform", ExecutorID: "mock",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: v1.PackageID, Version: 1},
	}
	second := domain.AgentDefinition{
		ID: "pin-v2-agent", Name: "pin v2 agent", ProjectID: "platform", ExecutorID: "mock",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: v2.PackageID, Version: 2},
	}
	for _, agent := range []domain.AgentDefinition{first, second} {
		if err := st.PutAgent(agent); err != nil {
			t.Fatal(err)
		}
	}
	wf := domain.WorkflowDefinition{
		ID: "pin-two-versions-workflow", Name: "pin two versions", ProjectID: "platform", SandboxProfileID: "test-native",
		Nodes: []domain.WorkflowNode{
			{ID: "v1", Name: "v1", Type: "agent", AgentID: first.ID, ExecutorID: "mock", MaxAttempts: 1},
			{ID: "v2", Name: "v2", Type: "agent", AgentID: second.ID, ExecutorID: "mock", MaxAttempts: 1},
		},
		Edges: []domain.WorkflowEdge{{Source: "v1", Target: "v2"}},
	}
	if err := st.PutWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	run, err := e.Start(wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]string{}
	for _, pin := range st.RunAssetPins(run.ID) {
		if pin.AssetKind == domain.RunAssetKindCapabilityPackage {
			got[pin.Version] = pin.Hash
		}
	}
	if len(got) != 2 || got[1] != v1.ManifestHash || got[2] != v2.ManifestHash {
		t.Fatalf("capability pins = %+v want v1=%s v2=%s", got, v1.ManifestHash, v2.ManifestHash)
	}
}

func TestRunStartRejectsMissingCapabilityPackageVersion(t *testing.T) {
	e, st := cvEEngine(t)
	e.executeRuns = false
	v1 := putCapabilityPackage(t, st, 1, "# v1")
	agent := domain.AgentDefinition{
		ID: "missing-pin-agent", Name: "missing pin agent", ProjectID: "platform", ExecutorID: "mock",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: v1.PackageID, Version: 1},
	}
	if err := st.PutAgent(agent); err != nil {
		t.Fatal(err)
	}
	wf := domain.WorkflowDefinition{
		ID: "missing-pin-workflow", Name: "missing pin workflow", ProjectID: "platform", SandboxProfileID: "test-native",
		Nodes: []domain.WorkflowNode{{ID: "work", Type: "agent", AgentID: agent.ID, ExecutorID: "mock", MaxAttempts: 1}},
	}
	if err := st.PutWorkflow(wf); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.Exec("DELETE FROM capability_package_versions WHERE package_id = ? AND version = ?", v1.PackageID, 1).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := e.Start(wf.ID, ""); err == nil || !strings.Contains(err.Error(), "能力包版本") {
		t.Fatalf("start err = %v", err)
	}
}

func capabilityPin(t *testing.T, pins []domain.RunAssetPin) domain.RunAssetPin {
	t.Helper()
	for _, pin := range pins {
		if pin.AssetKind == domain.RunAssetKindCapabilityPackage {
			return pin
		}
	}
	t.Fatalf("no capability package pin in %+v", pins)
	return domain.RunAssetPin{}
}
