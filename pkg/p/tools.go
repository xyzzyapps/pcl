package p

import (
	"context"
	"fmt"
	"pcl/pkg/core"
	"pcl/pkg/services"
	"pcl/pkg/shell"
	"pcl/pkg/skills"
	"strconv"
	"strings"
	"time"
)

// Env is the host environment default p tools bind to (files, skills, cancel).
type Env struct {
	FS     services.FSService
	Skills *skills.Registry
	Ctx    context.Context
}

// RegisterDefaultTools installs sh / sh_output / sh_kill / read_file / write_file / read_skill
// on the AI service. Safe to call more than once (last registration wins).
func RegisterDefaultTools(aiSvc services.AIService, env Env) {
	if aiSvc == nil {
		return
	}
	if env.Ctx == nil {
		env.Ctx = context.Background()
	}

	aiSvc.RegisterTool("sh", "Run a POSIX shell command (busybox sh on Windows, sh on Unix). Foreground wait grows Fibonacci (1s, 1s, 2s, 3s, …) while output is flowing; a silent slice backgrounds the process and returns a session id. Use sh_output / sh_kill. Optional timeout (ms, max 10m) waits that long even if silent. run_in_background=true starts immediately. Ctrl+C cancels a foreground wait.", map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"cmd":               map[string]interface{}{"type": "string", "description": "POSIX script to run"},
			"command":           map[string]interface{}{"type": "string", "description": "Alias for cmd"},
			"timeout":           map[string]interface{}{"type": "number", "description": "Optional hard foreground wait in milliseconds (max 600000). Default is Fibonacci slices that background on silence."},
			"timeout_ms":        map[string]interface{}{"type": "number"},
			"block_until_ms":    map[string]interface{}{"type": "number"},
			"run_in_background": map[string]interface{}{"type": "boolean", "description": "Start and return immediately with a session id"},
			"background":        map[string]interface{}{"type": "boolean"},
		},
	}, func(argMap map[string]interface{}) (*core.Value, error) {
		cmdStr := firstString(argMap, "cmd", "command")
		if cmdStr == "" {
			return core.NewString("Error: cmd parameter required"), nil
		}
		opts := shell.AwaitOpts{
			Background: firstBool(argMap, "run_in_background", "background"),
			Timeout:    firstDurationMS(argMap, "timeout", "timeout_ms", "block_until_ms"),
		}
		r := shell.StartAndAwait(env.Ctx, cmdStr, opts)
		return core.NewString(formatShellResult(r)), nil
	})

	aiSvc.RegisterTool("sh_output", "Read captured output from a background shell session started by sh.", map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"id": map[string]interface{}{"type": "string", "description": "Session id returned by sh (e.g. sh_1)"},
		},
		"required": []string{"id"},
	}, func(argMap map[string]interface{}) (*core.Value, error) {
		id := firstString(argMap, "id")
		if id == "" {
			return core.NewString("Error: id required"), nil
		}
		s, ok := shell.GetSession(id)
		if !ok {
			return core.NewString("Error: no shell session " + id), nil
		}
		out := strings.TrimSpace(s.Output())
		st := "exited"
		if s.Running() {
			st = "running"
		}
		if out == "" {
			out = "(no output yet)"
		}
		return core.NewString(fmt.Sprintf("[%s %s]\n%s", id, st, out)), nil
	})

	aiSvc.RegisterTool("sh_kill", "Stop a background shell session started by sh.", map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"id": map[string]interface{}{"type": "string", "description": "Session id returned by sh"},
		},
		"required": []string{"id"},
	}, func(argMap map[string]interface{}) (*core.Value, error) {
		id := firstString(argMap, "id")
		if id == "" {
			return core.NewString("Error: id required"), nil
		}
		if err := shell.KillSession(id); err != nil {
			return core.NewString("Error: " + err.Error()), nil
		}
		return core.NewString("killed " + id), nil
	})

	aiSvc.RegisterTool("read_file", "Read file contents from disk", map[string]interface{}{"path": "string"}, func(argMap map[string]interface{}) (*core.Value, error) {
		path, _ := argMap["path"].(string)
		if path == "" {
			return core.NewString("Error: path parameter required"), nil
		}
		if env.FS == nil {
			return core.NewString("Error: no filesystem"), nil
		}
		data, err := env.FS.ReadFile(path)
		if err != nil {
			return core.NewString(fmt.Sprintf("Error reading '%s': %v", path, err)), nil
		}
		return core.NewString(string(data)), nil
	})

	aiSvc.RegisterTool("write_file", "Write content to a file on disk", map[string]interface{}{"path": "string", "content": "string"}, func(argMap map[string]interface{}) (*core.Value, error) {
		path, _ := argMap["path"].(string)
		content, _ := argMap["content"].(string)
		if path == "" {
			return core.NewString("Error: path parameter required"), nil
		}
		if env.FS == nil {
			return core.NewString("Error: no filesystem"), nil
		}
		err := env.FS.WriteFile(path, []byte(content), 0644)
		if err != nil {
			return core.NewString(fmt.Sprintf("Error writing '%s': %v", path, err)), nil
		}
		return core.NewString(fmt.Sprintf("Successfully wrote %d bytes to '%s'", len(content), path)), nil
	})

	aiSvc.RegisterTool("read_skill", "Load a SKILL.md by name (full instructions). Use after seeing the skill catalog in the system prompt.", map[string]interface{}{"name": "string"}, func(argMap map[string]interface{}) (*core.Value, error) {
		name, _ := argMap["name"].(string)
		if name == "" {
			return core.NewString("Error: name parameter required"), nil
		}
		if env.Skills == nil {
			return core.NewString("Error: no skills registry"), nil
		}
		body, err := env.Skills.Read(name)
		if err != nil {
			return core.NewString(fmt.Sprintf("Error: %v", err)), nil
		}
		return core.NewString(body), nil
	})
}

func formatShellResult(r shell.SessionResult) string {
	body := strings.TrimSpace(r.Combined())
	if r.Running {
		var sb strings.Builder
		if body != "" {
			sb.WriteString(body)
			sb.WriteByte('\n')
		}
		sb.WriteString(fmt.Sprintf("Command still running in background (id %s pid %d).\n", r.ID, r.Pid))
		sb.WriteString("Use sh_output with that id to read new output, or sh_kill to stop it.")
		return sb.String()
	}
	if r.Err != nil {
		if body != "" {
			return fmt.Sprintf("%s\nError: %v", body, r.Err)
		}
		return fmt.Sprintf("Error: %v", r.Err)
	}
	if body == "" {
		return "(command completed with exit code 0)"
	}
	return body
}

func firstString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func firstBool(m map[string]interface{}, keys ...string) bool {
	for _, k := range keys {
		switch v := m[k].(type) {
		case bool:
			return v
		case string:
			b, err := strconv.ParseBool(v)
			if err == nil {
				return b
			}
		}
	}
	return false
}

func firstDurationMS(m map[string]interface{}, keys ...string) time.Duration {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		var ms float64
		switch t := v.(type) {
		case float64:
			ms = t
		case int:
			ms = float64(t)
		case int64:
			ms = float64(t)
		case string:
			n, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
			if err != nil {
				continue
			}
			ms = n
		default:
			continue
		}
		if ms < 0 {
			return -1
		}
		if ms == 0 {
			continue
		}
		return time.Duration(ms) * time.Millisecond
	}
	return 0
}
