package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPresetCombosHTTPListsReadOnlyRegistry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := gin.New()
	registerPresetRoutes(g, &presetHandlers{})
	server := httptest.NewServer(g)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/preset-combos")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	var body struct {
		Items []struct {
			ID       string `json:"id"`
			ReadOnly bool   `json:"readonlyTemplate"`
			Flow     struct {
				Nodes []json.RawMessage `json:"nodes"`
			} `json:"flow"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 8 {
		t.Fatalf("items = %d, want 8", len(body.Items))
	}
	for _, item := range body.Items {
		if !item.ReadOnly || len(item.Flow.Nodes) == 0 {
			t.Fatalf("combo %+v is not a read-only flow", item)
		}
	}

	missing, err := http.Get(server.URL + "/api/preset-combos/nope")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown combo status = %d", missing.StatusCode)
	}
}

func TestPresetPreflightHTTPReturnsExplicitBlockers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g := gin.New()
	registerPresetRoutes(g, &presetHandlers{})
	server := httptest.NewServer(g)
	defer server.Close()

	body := `{"comboId":"preset-small-change","items":[{"key":"pinned-binary","status":"supported"}]}`
	response, err := http.Post(server.URL+"/api/preset-combos/preflight", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	var report struct {
		Ready    bool     `json:"ready"`
		Blockers []string `json:"blockers"`
		Items    []struct {
			Key    string `json:"key"`
			Status string `json:"status"`
		} `json:"items"`
	}
	if err := json.NewDecoder(response.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if report.Ready || len(report.Blockers) == 0 || len(report.Items) != 10 {
		t.Fatalf("report = %+v", report)
	}
	if report.Items[0].Status != "supported" {
		t.Fatalf("first item = %+v", report.Items[0])
	}
}
