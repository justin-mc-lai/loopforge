package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

type capabilityHTTPEnv struct {
	store  *repo.Store
	router *gin.Engine
}

func newCapabilityHTTPEnv(t *testing.T) *capabilityHTTPEnv {
	t.Helper()
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	d := &deps{repo: s, engine: engine.New(s, nil)}
	g := gin.New()
	registerCapabilityPackageRoutes(g, &capabilityPackagesHandlers{deps: d})
	return &capabilityHTTPEnv{store: s, router: g}
}

func (env *capabilityHTTPEnv) do(t *testing.T, method, target string, body any) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	return env.doAuth(t, method, target, body, "")
}

func (env *capabilityHTTPEnv) doAuth(t *testing.T, method, target string, body any, bearer string) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	return rec, rec.Body.Bytes()
}

func capabilityImportRequest(version int, files map[string]domain.CapabilityPackageUpload) domain.CapabilityPackageImport {
	return domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: "pstack-e2e", Name: "pstack e2e", Shared: true,
			Source:  domain.CapabilityPackageSource{Provider: "pstack", Repo: "github.com/example/pstack", Commit: "c0ffee"},
			License: "MIT",
		},
		Version: version,
		Files:   files,
	}
}

type capabilityExportResponse struct {
	PackageID    string                                        `json:"packageId"`
	Version      int                                           `json:"version"`
	ManifestHash string                                        `json:"manifestHash"`
	Entries      []domain.CapabilityPackageEntry               `json:"entries"`
	Files        map[string]domain.CapabilityPackageExportFile `json:"files"`
}

func TestCapabilityPackageHTTPRoundTripAndImmutableVersion(t *testing.T) {
	env := newCapabilityHTTPEnv(t)
	files := map[string]domain.CapabilityPackageUpload{
		"skills/alpha/SKILL.md":      {Content: "# alpha\n\nsee [beta](../beta/SKILL.md)\n"},
		"skills/beta/SKILL.md":       {Content: "# beta\n"},
		"skills/beta/scripts/run.sh": {Content: "#!/bin/sh\necho beta\n", Mode: 0o755},
		"hooks/session-start.sh":     {Content: "#!/bin/sh\necho hook\n", Mode: 0o755},
		"agents/reviewer.md":         {Content: "# reviewer\n"},
		"references/guide.md":        {Content: "# guide\n"},
	}
	rec, raw := env.do(t, http.MethodPost, "/api/capability-packages/import", capabilityImportRequest(1, files))
	if rec.Code != http.StatusCreated {
		t.Fatalf("import status = %d body = %s", rec.Code, raw)
	}
	var detail capabilityPackageDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Version == nil || detail.Version.Version != 1 || detail.Integrity == nil || !detail.Integrity.OK {
		t.Fatalf("import detail = %+v", detail)
	}
	if detail.EntryCounts[domain.CapabilityStatusSupported] == 0 || detail.EntryCounts[domain.CapabilityStatusNeedsApproval] != 2 {
		t.Fatalf("entry counts = %v", detail.EntryCounts)
	}
	for _, entry := range detail.Version.Entries {
		if entry.Status == "" || entry.Kind == "" || entry.Effect == "" {
			t.Fatalf("entry without explicit status: %+v", entry)
		}
	}

	rec, raw = env.do(t, http.MethodGet, "/api/capability-packages/pstack-e2e/versions/1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("version status = %d body = %s", rec.Code, raw)
	}
	var stored capabilityPackageDetail
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Version.ManifestHash != detail.Version.ManifestHash {
		t.Fatalf("manifest hash changed between reads")
	}

	rec, raw = env.do(t, http.MethodGet, "/api/capability-packages/pstack-e2e/versions/1/integrity", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("integrity status = %d body = %s", rec.Code, raw)
	}
	var report domain.CapabilityIntegrityReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Missing != 0 || report.Mismatched != 0 || len(report.Entries) != len(files) {
		t.Fatalf("integrity report = %+v", report)
	}

	rec, raw = env.do(t, http.MethodGet, "/api/capability-packages/pstack-e2e/versions/1/export", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d body = %s", rec.Code, raw)
	}
	var exported capabilityExportResponse
	if err := json.Unmarshal(raw, &exported); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, ok := exported.Files[name]
		if !ok {
			t.Fatalf("export missing %s", name)
		}
		body, err := base64.StdEncoding.DecodeString(got.ContentBase64)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != want.Content {
			t.Fatalf("%s bytes = %q want %q", name, body, want.Content)
		}
		if got.Mode != domain.NormalizeSkillFileMode(want.Mode) {
			t.Fatalf("%s mode = %#o want %#o", name, got.Mode, want.Mode)
		}
	}
	// The relative reference stays resolvable against the exported tree.
	alpha := exported.Files["skills/alpha/SKILL.md"]
	body, _ := base64.StdEncoding.DecodeString(alpha.ContentBase64)
	reference := "../beta/SKILL.md"
	if !strings.Contains(string(body), reference) {
		t.Fatalf("reference missing from alpha: %q", body)
	}
	resolved := path.Clean(path.Join(path.Dir("skills/alpha/SKILL.md"), reference))
	if _, ok := exported.Files[resolved]; !ok {
		t.Fatalf("neighbor %s not exported", resolved)
	}

	// Bump to v2. The stored v1 manifest and bytes must not change.
	v2 := capabilityImportRequest(2, map[string]domain.CapabilityPackageUpload{
		"skills/alpha/SKILL.md": {Content: "# alpha v2\n"},
	})
	rec, raw = env.do(t, http.MethodPost, "/api/capability-packages/import", v2)
	if rec.Code != http.StatusCreated {
		t.Fatalf("v2 import status = %d body = %s", rec.Code, raw)
	}
	rec, raw = env.do(t, http.MethodGet, "/api/capability-packages/pstack-e2e/versions/1/export", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("v1 export after bump status = %d body = %s", rec.Code, raw)
	}
	var stillV1 capabilityExportResponse
	if err := json.Unmarshal(raw, &stillV1); err != nil {
		t.Fatal(err)
	}
	if stillV1.ManifestHash != exported.ManifestHash {
		t.Fatalf("v1 manifest hash changed after v2 import")
	}
	stillAlpha, _ := base64.StdEncoding.DecodeString(stillV1.Files["skills/alpha/SKILL.md"].ContentBase64)
	if string(stillAlpha) != files["skills/alpha/SKILL.md"].Content {
		t.Fatalf("v1 bytes changed after v2 import: %q", stillAlpha)
	}

	// Re-importing an existing version is a conflict, never an overwrite.
	rec, raw = env.do(t, http.MethodPost, "/api/capability-packages/import", capabilityImportRequest(1, files))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate import status = %d body = %s", rec.Code, raw)
	}
}

func TestCapabilityPackageHTTPRejectsMissingPayloadAndUnknownPolicy(t *testing.T) {
	env := newCapabilityHTTPEnv(t)
	request := capabilityImportRequest(1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
		"scripts/run.sh":    {Content: "echo hi", Mode: 0o755},
	})
	request.Entries = []domain.CapabilityManifestEntry{{Path: "skills/missing/SKILL.md"}}
	rec, raw := env.do(t, http.MethodPost, "/api/capability-packages/import", request)
	if rec.Code != http.StatusBadRequest || !strings.Contains(string(raw), "没有对应 payload") {
		t.Fatalf("missing payload status = %d body = %s", rec.Code, raw)
	}

	request = capabilityImportRequest(1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
		"mystery/blob.bin":  {Content: "bytes"},
		"scripts/run.sh":    {Content: "echo hi", Mode: 0o755},
	})
	request.Entries = []domain.CapabilityManifestEntry{
		{Path: "skills/a/SKILL.md", Kind: "sorcery", Effect: "telepathy", Status: "fine"},
	}
	rec, raw = env.do(t, http.MethodPost, "/api/capability-packages/import", request)
	if rec.Code != http.StatusCreated {
		t.Fatalf("unknown policy status = %d body = %s", rec.Code, raw)
	}
	var detail capabilityPackageDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	for _, entry := range detail.Version.Entries {
		switch entry.Path {
		case "skills/a/SKILL.md", "mystery/blob.bin":
			if entry.Status != domain.CapabilityStatusUnverified {
				t.Fatalf("%s status = %s", entry.Path, entry.Status)
			}
		case "scripts/run.sh":
			if entry.Status != domain.CapabilityStatusNeedsApproval {
				t.Fatalf("executable status = %s", entry.Status)
			}
		}
	}
}

func TestCapabilityPackageHTTPDisableAndList(t *testing.T) {
	env := newCapabilityHTTPEnv(t)
	request := capabilityImportRequest(1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
	})
	if rec, raw := env.do(t, http.MethodPost, "/api/capability-packages/import", request); rec.Code != http.StatusCreated {
		t.Fatalf("import status = %d body = %s", rec.Code, raw)
	}
	rec, raw := env.do(t, http.MethodPost, "/api/capability-packages/pstack-e2e/disable", nil)
	if rec.Code != http.StatusOK || !strings.Contains(string(raw), `"disabled":true`) {
		t.Fatalf("disable status = %d body = %s", rec.Code, raw)
	}
	rec, raw = env.do(t, http.MethodGet, "/api/capability-packages", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", rec.Code, raw)
	}
	var list []capabilityPackageSummary
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Disabled || list[0].ManifestHash == "" {
		t.Fatalf("list = %+v", list)
	}
	// A disabled package still exposes its frozen version for existing pins.
	rec, _ = env.do(t, http.MethodGet, "/api/capability-packages/pstack-e2e/versions/1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disabled version status = %d", rec.Code)
	}
	// Binding a new role to a disabled package is rejected by the catalog
	// writer, not silently accepted.
	agent := domain.AgentDefinition{
		ID: "late-agent", Name: "late agent", ProjectID: "platform",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: "pstack-e2e", Version: 1},
	}
	if err := env.store.PutAgent(agent); err == nil || !strings.Contains(err.Error(), "禁用") {
		t.Fatalf("disabled binding err = %v", err)
	}
}

// newCapabilityAuthEnv enables authentication for one test and returns a
// non-admin user who can write proj-writer but is not a platform admin.
func newCapabilityAuthEnv(t *testing.T) (*capabilityHTTPEnv, string) {
	t.Helper()
	t.Setenv("AGENTFLOW_AUTH_REQUIRED", "true")
	env := newCapabilityHTTPEnv(t)
	user := domain.User{ID: 4101, LoginName: "pkg-writer", ChineseName: "pkg writer"}
	if err := env.store.PutUser(user); err != nil {
		t.Fatal(err)
	}
	raw := "afp_capability_writer_token"
	sum := sha256.Sum256([]byte(raw))
	if err := env.store.PutAPIToken(domain.APIToken{
		ID: "tok-pkg-writer", UserID: user.ID, TokenHash: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.PutProject(domain.Project{
		ID: "proj-writer", Name: "writer project",
		Members: []domain.ProjectMember{{UserID: user.ID, Role: domain.ProjectRoleMember}},
	}); err != nil {
		t.Fatal(err)
	}
	return env, raw
}

func seedCapabilityPackage(t *testing.T, st *repo.Store, id, projectID string) {
	t.Helper()
	in := domain.CapabilityPackageImport{
		Package: domain.CapabilityPackage{
			ID: id, Name: id, ProjectID: projectID,
			Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
		},
		Version: 1,
		Files:   map[string]domain.CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "# A"}},
	}
	built, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	in.Package.LatestVersion = 1
	if err := st.ImportCapabilityPackage(in.Package, built, files); err != nil {
		t.Fatal(err)
	}
}

// The request body must never decide who owns an existing package. These are
// the two probes the independent reviewer reproduced against 022ad0a: a
// project writer importing a new version into a platform-shared package or a
// foreign project's package, then owning or disabling it.
func TestCapabilityPackageProjectWriterCannotHijackStoredOwner(t *testing.T) {
	env, bearer := newCapabilityAuthEnv(t)
	// A foreign project with a different owner is not an open project, so the
	// writer below cannot pass the stored-owner check through the open-project
	// fallback.
	if err := env.store.PutProject(domain.Project{ID: "proj-foreign", Name: "foreign project", OwnerID: 9999}); err != nil {
		t.Fatal(err)
	}
	seedCapabilityPackage(t, env.store, "pkg-shared", "")
	seedCapabilityPackage(t, env.store, "pkg-foreign", "proj-foreign")
	seedCapabilityPackage(t, env.store, "pkg-own", "proj-writer")

	importAs := func(packageID, projectID string, version int) (*httptest.ResponseRecorder, []byte) {
		request := capabilityImportRequest(version, map[string]domain.CapabilityPackageUpload{
			"skills/a/SKILL.md": {Content: fmt.Sprintf("# v%d", version)},
		})
		request.Package.ID = packageID
		request.Package.ProjectID = projectID
		request.Package.Shared = false
		return env.doAuth(t, http.MethodPost, "/api/capability-packages/import", request, bearer)
	}

	for _, tc := range []struct {
		name      string
		id        string
		wantOwner string
	}{
		{name: "shared package", id: "pkg-shared", wantOwner: ""},
		{name: "foreign package", id: "pkg-foreign", wantOwner: "proj-foreign"},
	} {
		rec, raw := importAs(tc.id, "proj-writer", 2)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s hijack status = %d body = %s", tc.name, rec.Code, raw)
		}
		stored, ok := env.store.CapabilityPackage(tc.id)
		if !ok {
			t.Fatalf("%s disappeared", tc.name)
		}
		if stored.ProjectID != tc.wantOwner || stored.LatestVersion != 1 || stored.Name != tc.id || stored.Source.Commit != "" || stored.License != "MIT" {
			t.Fatalf("%s mutated by rejected import: %+v", tc.name, stored)
		}
		if _, exists := env.store.CapabilityPackageVersion(tc.id, 2); exists {
			t.Fatalf("%s stored version 2 after rejected import", tc.name)
		}
	}

	// Sending the stored foreign projectId still fails: the caller is not a
	// writer of that project, so the stored-owner branch also rejects.
	rec, raw := importAs("pkg-foreign", "proj-foreign", 2)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign project-id import status = %d body = %s", rec.Code, raw)
	}
	if stored, _ := env.store.CapabilityPackage("pkg-foreign"); stored.ProjectID != "proj-foreign" || stored.LatestVersion != 1 {
		t.Fatalf("foreign package mutated by matching projectId: %+v", stored)
	}

	// Positive control: the same writer may add a version to their own
	// project package, so the rejections above are authorization, not a
	// blanket denial of this user.
	rec, raw = importAs("pkg-own", "proj-writer", 2)
	if rec.Code != http.StatusCreated {
		t.Fatalf("own package import status = %d body = %s", rec.Code, raw)
	}

	// Disable/enable use the same stored ownership check.
	for _, id := range []string{"pkg-shared", "pkg-foreign"} {
		rec, raw := env.doAuth(t, http.MethodPost, "/api/capability-packages/"+id+"/disable", nil, bearer)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("disable %s status = %d body = %s", id, rec.Code, raw)
		}
	}
	rec, raw = env.doAuth(t, http.MethodPost, "/api/capability-packages/pkg-own/disable", nil, bearer)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable own package status = %d body = %s", rec.Code, raw)
	}
}

func TestCapabilityPackageHTTPRequiresPlatformAdminForSharedImport(t *testing.T) {
	if !authRequired() {
		t.Skip("auth is disabled in this test environment")
	}
	env := newCapabilityHTTPEnv(t)
	request := capabilityImportRequest(1, map[string]domain.CapabilityPackageUpload{"skills/a/SKILL.md": {Content: "# A"}})
	rec, _ := env.do(t, http.MethodPost, "/api/capability-packages/import", request)
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated import status = %d", rec.Code)
	}
}

// A server-side read failure is a server fault: 500 with a generic message,
// never a 400 echoing the database error. A missing package stays 404.
func TestCapabilityPackageReadFailureAnswersServerError(t *testing.T) {
	env := newCapabilityHTTPEnv(t)
	request := capabilityImportRequest(1, map[string]domain.CapabilityPackageUpload{
		"skills/a/SKILL.md": {Content: "# A"},
	})
	if rec, raw := env.do(t, http.MethodPost, "/api/capability-packages/import", request); rec.Code != http.StatusCreated {
		t.Fatalf("import status = %d body = %s", rec.Code, raw)
	}
	rec, raw := env.do(t, http.MethodGet, "/api/capability-packages/absent", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing package status = %d body = %s", rec.Code, raw)
	}

	if err := env.store.DB.Exec("DROP TABLE capability_package_files").Error; err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		"/api/capability-packages/pstack-e2e/versions/1/integrity",
		"/api/capability-packages/pstack-e2e",
		"/api/capability-packages/pstack-e2e/versions/1/export",
	} {
		rec, raw = env.do(t, http.MethodGet, target, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s read failure status = %d body = %s", target, rec.Code, raw)
		}
		if strings.Contains(string(raw), "capability_package_files") || strings.Contains(string(raw), "no such table") {
			t.Fatalf("%s leaked the SQL error: %s", target, raw)
		}
	}

	if err := env.store.DB.Exec("DROP TABLE capability_packages").Error; err != nil {
		t.Fatal(err)
	}
	rec, raw = env.do(t, http.MethodGet, "/api/capability-packages", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("list read failure status = %d body = %s", rec.Code, raw)
	}
	if strings.Contains(string(raw), "no such table") {
		t.Fatalf("list leaked the SQL error: %s", raw)
	}
}
