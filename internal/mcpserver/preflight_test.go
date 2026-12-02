package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"agentflow/internal/application"
)

func TestPreflightCheckToolRegistered(t *testing.T) {
	var found *application.Operation
	for _, op := range application.PublicOperations() {
		if op.Name == "preflight_check" {
			op := op
			found = &op
			break
		}
	}
	if found == nil {
		t.Fatal("preflight_check tool is not in the public operation manifest")
	}
	if found.Method != "GET" || found.Path != "/api/preflight" || !found.ReadOnly {
		t.Fatalf("preflight_check operation = %+v", found)
	}

	schema := ToolInputSchema(*found)
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, key := range []string{"issueId", "repositoryId"} {
		if !strings.Contains(text, key) {
			t.Fatalf("preflight_check schema missing %q: %s", key, text)
		}
	}
}
