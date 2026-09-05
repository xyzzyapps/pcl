package p

import (
	"fmt"
	"pcl/pkg/core"
	"pcl/pkg/services"
)

// ServiceExecutor runs tool calls against functions registered on an AIService.
// Used by the standalone p binary and by hosts that do not have a PCL interpreter.
type ServiceExecutor struct {
	AI services.AIService
}

func (e ServiceExecutor) ExecuteToolCall(call *core.ToolCall) (*core.Value, error) {
	if call == nil {
		return core.NewNull(), nil
	}
	if call.ExecFn != nil {
		return call.ExecFn(call.Arguments)
	}
	if e.AI != nil {
		if tc, ok := e.AI.GetTool(call.Name); ok && tc.ExecFn != nil {
			return tc.ExecFn(call.Arguments)
		}
	}
	return nil, fmt.Errorf("unknown tool %s", call.Name)
}

func (e ServiceExecutor) ListTools() []*core.ToolCall {
	if e.AI == nil {
		return nil
	}
	return e.AI.ListTools()
}
