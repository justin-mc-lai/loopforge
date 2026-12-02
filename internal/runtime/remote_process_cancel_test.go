package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestPrepareRemoteCancellationKillsProcessGroup(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required for parent/child cancellation probe")
	}
	for _, driver := range []string{"local", "process_helper"} {
		t.Run(driver, func(t *testing.T) {
			workspace := t.TempDir()
			prepared, err := NewExecutorRunner().PrepareRemote(workspace, RemoteInvocation{
				InvocationID: "cancel", Driver: "runner",
				Executor: domain.ExecutorDefinition{Kind: "custom", Binary: python},
				Agent:    domain.AgentDefinition{ID: "agent"}, Prompt: "probe",
			})
			if err != nil {
				t.Fatal(err)
			}
			ready, effect := filepath.Join(workspace, "ready"), filepath.Join(workspace, "effect")
			child := `import os,sys,time
with open(sys.argv[1]+'.tmp','w') as f: f.write(str(os.getpid()))
os.replace(sys.argv[1]+'.tmp',sys.argv[1])
time.sleep(1)
open(sys.argv[2],'w').write('escaped')
`
			parent := `import subprocess,sys
subprocess.run([sys.executable,'-c',sys.argv[1],sys.argv[2],sys.argv[3]],check=True)
`
			command := prepared.Command
			command.Argv = []string{python, "-c", parent, child, ready, effect}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var cmd *exec.Cmd
			if driver == "local" {
				cmd, err = (&localSandbox{workspace: workspace}).command(ctx, command, os.Environ())
			} else {
				// Exercise processSandbox's cancellation wiring without claiming
				// Linux verifies macOS Seatbelt policy or sandbox-exec behavior.
				shim := filepath.Join(workspace, "sandbox-exec-shim")
				if err := os.WriteFile(shim, []byte("#!/bin/sh\nshift 2\nexec \"$@\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				cmd, err = (&processSandbox{workspace: workspace, driver: "seatbelt", binary: shim}).command(ctx, command, os.Environ())
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill() }()
			waitConversationMarker(t, ready)
			pid, err := os.ReadFile(ready)
			if err != nil {
				t.Fatal(err)
			}
			cancel()
			if err := cmd.Wait(); err == nil {
				t.Fatal("cancelled parent succeeded")
			}
			time.Sleep(1100 * time.Millisecond)
			if _, err := os.Stat(effect); !os.IsNotExist(err) {
				t.Fatalf("child survived cancellation and wrote effect: %v", err)
			}
			if runtime.GOOS == "linux" {
				stat, err := os.ReadFile(fmt.Sprintf("/proc/%s/stat", strings.TrimSpace(string(pid))))
				if err == nil {
					fields := strings.Fields(string(stat)[strings.LastIndex(string(stat), ")")+1:])
					if len(fields) == 0 || fields[0] != "Z" {
						t.Fatalf("child still live after cancellation: %s", stat)
					}
				} else if !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			t.Logf("%s parent exited; child %s cannot run or write its delayed effect", driver, pid)
		})
	}
}
