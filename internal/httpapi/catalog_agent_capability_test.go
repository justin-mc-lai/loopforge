package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/engine"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

type agentSaveEnv struct {
	store  *repo.Store
	router *gin.Engine
}

func newAgentSaveEnv(t *testing.T) *agentSaveEnv {
	t.Helper()
	s, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.PutProject(domain.Project{ID: "pkg-proj", Name: "pkg project"}); err != nil {
		t.Fatal(err)
	}
	d := &deps{repo: s, engine: engine.New(s, nil)}
	g := gin.New()
	h := &catalogHandlers{deps: d}
	g.PUT("/api/agents", h.agents)
	g.GET("/api/agents", h.agents)
	return &agentSaveEnv{store: s, router: g}
}

func (env *agentSaveEnv) put(t *testing.T, body map[string]any) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/agents", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	return rec, rec.Body.Bytes()
}

func seedAgentPackage(t *testing.T, st *repo.Store) string {
	t.Helper()
	const id = "agent-pkg"
	for version, content := range map[int]string{1: "# v1", 2: "# v2"} {
		in := domain.CapabilityPackageImport{
			Package: domain.CapabilityPackage{
				ID: id, Name: id, Source: domain.CapabilityPackageSource{Provider: "pstack"}, License: "MIT",
			},
			Version: version,
			Files:   map[string]domain.CapabilityPackageUpload{"skills/a/SKILL.md": {Content: content}},
		}
		built, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		in.Package.LatestVersion = version
		if err := st.ImportCapabilityPackage(in.Package, built, files); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// The shipped full-object editor does not send capabilityPackage. Omitting
// the field must keep the stored binding, an unchanged binding must survive a
// disabled package, and only a new or changed binding is rejected.
func TestAgentSavePreservesCapabilityBindingEdits(t *testing.T) {
	env := newAgentSaveEnv(t)
	packageID := seedAgentPackage(t, env.store)
	agent := domain.AgentDefinition{
		ID: "role-a", Name: "Role A", ProjectID: "pkg-proj",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: packageID, Version: 1},
	}
	if err := env.store.PutAgent(agent); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetCapabilityPackageDisabled(packageID, true); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{
		"id": "role-a", "name": "Role A renamed", "projectId": "pkg-proj", "prompt": "brief",
		"rules": []string{}, "skills": []string{}, "mcpServers": []string{},
		"loop":          map[string]any{"enabled": false},
		"interventions": []any{}, "artifactOutputs": []any{}, "verification": []any{}, "hooks": []any{},
	}

	// Field omitted: the editor save must not clear the binding.
	rec, raw := env.put(t, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("omitted-field save status = %d body = %s", rec.Code, raw)
	}
	stored, ok := env.store.Agent("role-a")
	if !ok || stored.Name != "Role A renamed" {
		t.Fatalf("agent save did not apply unrelated edit: %+v", stored)
	}
	if stored.CapabilityPackage == nil || stored.CapabilityPackage.ID != packageID || stored.CapabilityPackage.Version != 1 {
		t.Fatalf("omitted capabilityPackage cleared the binding: %+v", stored.CapabilityPackage)
	}

	// Unchanged binding explicitly present: allowed even though the package
	// is disabled.
	body["capabilityPackage"] = map[string]any{"id": packageID, "version": 1}
	rec, raw = env.put(t, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("unchanged disabled binding status = %d body = %s", rec.Code, raw)
	}

	// A changed binding must not attach a role to a disabled package.
	body["capabilityPackage"] = map[string]any{"id": packageID, "version": 2}
	rec, raw = env.put(t, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("changed disabled binding status = %d body = %s", rec.Code, raw)
	}
	stored, _ = env.store.Agent("role-a")
	if stored.CapabilityPackage == nil || stored.CapabilityPackage.Version != 1 {
		t.Fatalf("rejected binding change mutated the stored binding: %+v", stored.CapabilityPackage)
	}

	// Explicit null remains a clear.
	body["capabilityPackage"] = nil
	rec, raw = env.put(t, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("explicit clear status = %d body = %s", rec.Code, raw)
	}
	stored, _ = env.store.Agent("role-a")
	if stored.CapabilityPackage != nil {
		t.Fatalf("explicit null did not clear the binding: %+v", stored.CapabilityPackage)
	}
}

// countingBody counts what the server pulls from a streamed request body.
type countingBody struct {
	r      io.Reader
	served int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.served += int64(n)
	return n, err
}

// fillBytes yields a fixed number of one repeated byte.
type fillBytes struct{ remaining int64 }

func (f *fillBytes) Read(p []byte) (int, error) {
	if f.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > f.remaining {
		p = p[:f.remaining]
	}
	for i := range p {
		p[i] = 'a'
	}
	f.remaining -= int64(len(p))
	return len(p), nil
}

// The body must be bounded before the agent save decodes it. The guard reads
// only the prefix it needs; a 64 MiB body must not be buffered to inspect one
// field, and the handler's own decode still rejects the oversized request.
func TestAgentSaveBoundsPeekBeforeDecode(t *testing.T) {
	env := newAgentSaveEnv(t)
	const fill = 64 << 20
	body := &countingBody{r: io.MultiReader(
		strings.NewReader(`{"id":"huge-agent","name":"`),
		&fillBytes{remaining: fill},
		strings.NewReader(`"}`),
	)}
	req := httptest.NewRequest(http.MethodPut, "/api/agents", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized save status = %d body = %s", rec.Code, rec.Body.String())
	}
	// The guard peeks at most 2 MiB and the decoder adds at most its own 2 MiB
	// cap. Reading the whole body means the unbounded buffer came back.
	if body.served > 6<<20 {
		t.Fatalf("server read %d bytes of a %d-byte body; the peek is unbounded", body.served, fill)
	}
}
