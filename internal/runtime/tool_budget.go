package runtime

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"agentflow/internal/domain"
)

var ErrToolBudget = errors.New("executor exceeded the tool budget")

// IsToolBudgetError also recognizes errors transported by a runner task.
func IsToolBudgetError(err error) bool {
	return errors.Is(err, ErrToolBudget) || (err != nil && strings.Contains(err.Error(), ErrToolBudget.Error()))
}

// ToolBudgetGuard owns one invocation's normalized tool-start budget.
// cancel must stop only that invocation, never its parent scheduler.
type ToolBudgetGuard struct {
	mu          sync.Mutex
	limit, used int
	seen        map[toolBudgetCall]struct{}
	err         error
	done        chan struct{}
	cancel      func()
	sink        EventSink
}

type toolBudgetCall struct {
	sessionID string
	callID    string
}

func NewToolBudgetGuard(limit int, cancel func(), sink EventSink) *ToolBudgetGuard {
	return &ToolBudgetGuard{limit: limit, cancel: cancel, sink: sink, done: make(chan struct{})}
}

func (g *ToolBudgetGuard) Handle(event domain.TelemetryEvent) {
	tripped := false
	g.mu.Lock()
	if g.limit > 0 && event.Category == "tool" && event.Name == "tool.call" && event.Phase == "start" {
		callID := event.ToolCallID
		if callID == "" && event.Tool != nil {
			callID = event.Tool.CallID
		}
		call := toolBudgetCall{sessionID: event.SessionID, callID: callID}
		_, duplicate := g.seen[call]
		if callID == "" || !duplicate {
			g.used++
			if callID != "" {
				if g.seen == nil {
					g.seen = make(map[toolBudgetCall]struct{})
				}
				g.seen[call] = struct{}{}
			}
		}
		if g.used > g.limit && g.err == nil {
			g.err = fmt.Errorf("%w of %d tool calls", ErrToolBudget, g.limit)
			tripped = true
			close(g.done)
		}
	}
	err := g.err
	g.mu.Unlock()
	if tripped {
		g.cancel()
	}
	if g.sink != nil {
		g.sink(event)
		if tripped {
			g.sink(domain.TelemetryEvent{Category: "lifecycle", Name: "executor.tool_budget_exceeded", Phase: "finish", Level: "error", Message: err.Error()})
		}
	}
}

func (g *ToolBudgetGuard) Err() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}

func (g *ToolBudgetGuard) Done() <-chan struct{} { return g.done }
