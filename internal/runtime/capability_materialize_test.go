package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

func TestMaterializeInvocationWritesCapabilityPackageAndPlugin(t *testing.T) {
	version, files := capabilityRuntimeFixture(t)
	workspace := t.TempDir()
	agent := domain.AgentDefinition{
		ID: "pstack-role", Name: "pstack role",
		CapabilityPackage: &domain.AgentCapabilityPackage{ID: version.PackageID, Version: version.Version},
	}
	compiled, err := materializeInvocation(workspace, "capability-invocation", domain.ExecutorDefinition{Kind: "opencode"}, agent, domain.AgentAssetBundle{
		CapabilityPackage: &version,
		CapabilityFiles:   files,
	}, InvocationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if compiled.CapabilityRoot != ".agentflow/capability/"+version.PackageID {
		t.Fatalf("capability root = %q", compiled.CapabilityRoot)
	}
	wantPlugin := filepath.ToSlash(filepath.Join(workspace, filepath.FromSlash(compiled.CapabilityRoot), "opencode"))
	if len(compiled.PluginPaths) != 1 || compiled.PluginPaths[0] != wantPlugin {
		t.Fatalf("plugin paths = %v, want %s", compiled.PluginPaths, wantPlugin)
	}
	if _, err := os.Stat(filepath.Join(filepath.FromSlash(compiled.PluginPaths[0]), "index.js")); err != nil {
		t.Fatalf("plugin payload missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, filepath.FromSlash(compiled.CapabilityRoot), "skills", "alpha", "SKILL.md")); err != nil {
		t.Fatalf("package payload missing: %v", err)
	}
}

func TestOpenCodeCommandCarriesCapabilityPlugins(t *testing.T) {
	command := AgentCLICommand(AgentCLIOpenCode, AgentCLICommandOptions{
		Model: "m", Prompt: "p", Plugins: []string{".agentflow/capability/pstack/opencode"},
	})
	if len(command.AgentCLI.Plugins) != 1 || command.AgentCLI.Plugins[0] != ".agentflow/capability/pstack/opencode" {
		t.Fatalf("command plugins = %v", command.AgentCLI.Plugins)
	}
}

func TestApplyAgentCLICredentialOpenCodeWritesPlugins(t *testing.T) {
	home := HostAgentCLIHome(t.TempDir())
	_, env, err := ApplyAgentCLICredential(AgentCLIOpenCode, ProviderCredential{
		APIKey: "test-key", BaseURL: "http://127.0.0.1:9999", Protocol: AgentCLIProtocolChat,
	}, AgentCLIOptions{
		Model: "test-model", Plugins: []string{".agentflow/capability/pstack/opencode"},
	}, home, home.Path(), []string{"opencode", "run"})
	if err != nil {
		t.Fatal(err)
	}
	content := env["OPENCODE_CONFIG_CONTENT"]
	if !strings.Contains(content, `"plugins"`) || !strings.Contains(content, "capability/pstack/opencode") {
		t.Fatalf("opencode config missing plugins: %s", content)
	}
}

func TestApplyAgentCLICredentialOpenCodeUsesFirstModelWhenUnset(t *testing.T) {
	home := HostAgentCLIHome(t.TempDir())
	_, env, err := ApplyAgentCLICredential(AgentCLIOpenCode, ProviderCredential{
		APIKey: "test-key", BaseURL: "http://127.0.0.1:9999", Protocol: AgentCLIProtocolChat,
		Models: []domain.CLIModel{{ID: "group/daily", Name: "daily"}},
	}, AgentCLIOptions{}, home, home.Path(), []string{"opencode", "run"})
	if err != nil {
		t.Fatal(err)
	}
	if content := env["OPENCODE_CONFIG_CONTENT"]; !strings.Contains(content, `"agentflow/group/daily"`) {
		t.Fatalf("default model not selected: %s", content)
	}
}

func TestDockerMaterializationUsesGuestPluginPath(t *testing.T) {
	version, files := capabilityRuntimeFixture(t)
	workspace := t.TempDir()
	compiled, err := materializeInvocationForDriver(workspace, "docker-capability", domain.ExecutorDefinition{Kind: "opencode"},
		domain.AgentDefinition{ID: "pstack-role", Name: "role"},
		domain.AgentAssetBundle{CapabilityPackage: &version, CapabilityFiles: files}, InvocationOptions{}, "docker")
	if err != nil {
		t.Fatal(err)
	}
	want := "/workspace/.agentflow/capability/" + version.PackageID + "/opencode"
	if len(compiled.PluginPaths) != 1 || compiled.PluginPaths[0] != want {
		t.Fatalf("docker plugin path = %v, want %s", compiled.PluginPaths, want)
	}
}
