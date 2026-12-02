package runtime

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestExecutorToolBudgetDockerLiveDescendants(t *testing.T) {
	name := os.Getenv("LF_BUDGET_DOCKER_CONTAINER")
	if name == "" {
		t.Skip("requires an opt-in Linux Docker container with Docker socket and CLI")
	}
	t.Setenv("AGENTFLOW_SOP_NODE_TOOL_BUDGET", "1")
	t.Setenv("AGENTFLOW_RUNTIME_CLI_DIR", "")
	workspace := t.TempDir()
	ready, effect := filepath.Join(workspace, "ready"), filepath.Join(workspace, "effect")
	child := `import os,sys,time
os.setsid()
open(sys.argv[1],'w').close()
time.sleep(1)
open(sys.argv[2],'w').write('escaped')
`
	parent := `import json,os,subprocess,sys,time
subprocess.Popen([sys.executable,'-c',sys.argv[1],sys.argv[2],sys.argv[3]])
while not os.path.exists(sys.argv[2]): time.sleep(0.01)
for id in ['one','two']:
 print(json.dumps({'type':'assistant','session_id':'probe','message':{'content':[{'type':'tool_use','id':id,'name':'Read','input':{}}]}}),flush=True)
time.sleep(30)
`
	script := filepath.Join(workspace, "agent.py")
	if err := os.WriteFile(script, []byte(parent), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(workspace, "probe-cli")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexec python3 "+quote(script)+" "+quote(child)+" "+quote(ready)+" "+quote(effect)+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	sb := &dockerSandbox{name: name, workspace: workspace, started: true,
		dockerfile: domain.DockerfileDefinition{Content: IsolatedDockerfile}}
	t.Setenv("AGENTFLOW_ISOLATED_IMAGE", "live-probe")
	if len(sb.toolchainExecEnv()) != 0 || sb.requirements.ConversationRoot != "" {
		t.Fatal("probe must exercise no-conversation-root/no-toolchain route")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var starts int
	_, err := NewExecutorRunner().Run(ctx, sb, "docker-budget-probe",
		domain.ExecutorDefinition{Kind: "codebuddy", Binary: binary, Protocol: "stream-json"},
		domain.AgentDefinition{ID: "probe"}, domain.AgentAssetBundle{}, "probe", InvocationOptions{DisableBrowser: true},
		func(event domain.TelemetryEvent) {
			if event.Name == "process.stderr" {
				t.Log(event.Message)
			}
			if event.Category == "tool" && event.Phase == "start" {
				starts++
			}
		})
	if !errors.Is(err, ErrToolBudget) || starts != 2 || ctx.Err() != nil {
		t.Fatalf("err=%v starts=%d parent=%v", err, starts, ctx.Err())
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(effect); !os.IsNotExist(err) {
		t.Fatalf("Docker SOP detached child survived budget cancellation: %v", err)
	}
	// The supervisor must finish and reap, not merely suppress output.
	output, err := exec.Command("docker", "exec", name, "python3", "-c", `import os,sys
for name in os.listdir('/proc'):
 if not name.isdigit(): continue
 if int(name)==os.getpid(): continue
 try:
  args=open('/proc/'+name+'/cmdline','rb').read().split(b'\0')
 except FileNotFoundError: continue
 if len(args)>1 and args[1]==sys.argv[1].encode(): sys.exit('SOP parent still running: '+name)
 if len(args)>2 and args[1]==b'-c' and b'prctl(36,1,0,0,0)' in args[2] and sys.argv[2].encode() in args: sys.exit('SOP supervisor still running: '+name)
`, script, binary).CombinedOutput()
	if err != nil {
		t.Fatalf("process lookup failed: %s %v", output, err)
	}
	t.Log("actual ExecutorRunner.Run -> dockerSandbox.Exec -> docker exec stopped SOP at two unique starts; detached child had no delayed effect; parent and supervisor absent")
}

func TestDockerShellWithoutPythonLive(t *testing.T) {
	name := os.Getenv("LF_BUDGET_SHELL_CONTAINER")
	if name == "" {
		t.Skip("requires an opt-in Python-free Docker container")
	}
	t.Setenv("AGENTFLOW_RUNTIME_CLI_DIR", "")
	sb := &dockerSandbox{name: name, started: true}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := sb.Exec(ctx, CommandSpec{Provider: "script", OwnProcessGroup: true, Argv: []string{"sh", "-c", "if command -v python3; then exit 9; fi; printf shell-without-python"}}, nil)
	if err != nil || strings.TrimSpace(out) != "shell-without-python" {
		t.Fatalf("Python-free shell script output=%q err=%v", out, err)
	}
}
