// Package p is the standalone prompt/agent command used by PCL and by other shells.
//
// Other programs import this package and call [Host.Run]. The CLI is cmd/p.
package p

import (
	"context"
	"fmt"
	"io"
	"pcl/pkg/ai"
	"pcl/pkg/core"
	"pcl/pkg/services"
	"strconv"
)

const Version = "0.1.0"

// Options controls a single p / prompt / agent invocation.
type Options struct {
	Prompt       string
	FollowTools  bool // default true: ReAct loop until the model stops calling tools
	MaxTurns     int
	Model        string
	SystemPrompt string
	Temperature  float64
	StreamWriter io.Writer
	Chat         *[]*services.AIMessage
}

// DefaultOptions is the p(...) default: follow tool_calls, max 50 turns.
// Temperature is left zero ("unset") so Run can take it from config before
// falling back to 0.7.
func DefaultOptions() Options {
	return Options{
		FollowTools: true,
		MaxTurns:    50,
	}
}

// ApplyDict applies PCL `with { agent: false, max_turns: N }` options.
func (o *Options) ApplyDict(d map[string]*core.Value) {
	if o == nil || d == nil {
		return
	}
	if ag, exists := d["agent"]; exists && !ag.IsTruthy() {
		o.FollowTools = false
	}
	if mt, exists := d["max_turns"]; exists {
		if turns, err := mt.AsInt(); err == nil && turns > 0 {
			o.MaxTurns = int(turns)
			if turns == 1 {
				o.FollowTools = false
			}
		}
	}
}

// Host is a p-command runner bound to an AI client and tool executor.
type Host struct {
	AI   services.AIService
	Exec ai.ToolExecutor
	Cfg  services.ConfigService
}

// New binds an AI service and optional executor. If exec is nil, tools
// registered on the AI service are executed directly.
func New(aiSvc services.AIService, exec ai.ToolExecutor) *Host {
	h := &Host{AI: aiSvc, Exec: exec}
	if h.Exec == nil {
		h.Exec = ServiceExecutor{AI: aiSvc}
	}
	return h
}

// FromLocator builds a Host from the service locator.
func FromLocator(loc *services.ServiceLocator, exec ai.ToolExecutor) *Host {
	var aiSvc services.AIService
	var cfg services.ConfigService
	if loc != nil {
		aiSvc = loc.AI()
		cfg = loc.Config()
	}
	h := New(aiSvc, exec)
	h.Cfg = cfg
	return h
}

// Run executes the p command: either a ReAct tool loop (default) or a single completion.
func (h *Host) Run(ctx context.Context, opts Options) (*core.Response, error) {
	if h == nil || h.AI == nil {
		return nil, fmt.Errorf("p: no AI service")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h.fillOpts(&opts)

	follow := opts.FollowTools
	if opts.MaxTurns == 1 {
		follow = false
	}

	if follow {
		aopts := ai.DefaultAgentOptions()
		aopts.MaxTurns = opts.MaxTurns
		aopts.Model = opts.Model
		aopts.SystemPrompt = opts.SystemPrompt
		aopts.Chat = opts.Chat
		aopts.StreamWriter = opts.StreamWriter
		resp, err := ai.RunReActLoop(ctx, h.AI, h.Exec, opts.Prompt, aopts)
		if err != nil {
			return nil, fmt.Errorf("agent execution error: %w", err)
		}
		return resp, nil
	}

	req := &services.AIRequest{
		Prompt:       opts.Prompt,
		SystemPrompt: opts.SystemPrompt,
		Model:        opts.Model,
		Temperature:  opts.Temperature,
		Tools:        h.AI.ListTools(),
		StreamWriter: opts.StreamWriter,
	}
	resp, err := h.AI.Prompt(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("AI prompt execution error: %w", err)
	}
	appendChatTurn(opts.Chat, opts.SystemPrompt, opts.Prompt, resp)
	return resp, nil
}

func (h *Host) fillOpts(opts *Options) {
	if opts.MaxTurns <= 0 {
		opts.MaxTurns = 50
	}
	if h.Cfg != nil {
		if opts.Model == "" {
			opts.Model = h.Cfg.Get("model")
		}
		if opts.SystemPrompt == "" {
			opts.SystemPrompt = h.Cfg.Get("system_prompt")
		}
		if opts.Temperature == 0 {
			if t, err := strconv.ParseFloat(h.Cfg.Get("temperature"), 64); err == nil {
				opts.Temperature = t
			}
		}
	}
	if opts.Temperature == 0 {
		opts.Temperature = 0.7
	}
}

func appendChatTurn(chat *[]*services.AIMessage, systemPrompt, userText string, resp *core.Response) {
	if chat == nil || resp == nil {
		return
	}
	if len(*chat) == 0 {
		*chat = []*services.AIMessage{{Role: "system", Content: systemPrompt}}
	}
	*chat = append(*chat,
		&services.AIMessage{Role: "user", Content: userText},
		&services.AIMessage{Role: "assistant", Content: resp.Text, Reasoning: resp.Reasoning, ToolCalls: resp.ToolCalls},
	)
}
