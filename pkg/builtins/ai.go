package builtins

import (
	"fmt"
	"pcl/pkg/ai"
	"pcl/pkg/core"
	"pcl/pkg/interp"
	"pcl/pkg/p"
	"pcl/pkg/services"
	"strings"
)

// RegisterAIBuiltins registers prompt, tool management, and ReAct agent primitives.
func RegisterAIBuiltins(in *interp.Interpreter) {
	// Register the default AI tools once, on the first interpreter that asks.
	// The tools live on the shared AI service, so re-registering them from a
	// second (per-agent) interpreter would clobber their captured context.
	if in.Services != nil && in.Services.AI() != nil {
		if _, ok := in.Services.AI().GetTool("sh"); !ok {
			p.RegisterDefaultTools(in.Services.AI(), p.Env{
				FS:     in.Services.FS(),
				Skills: in.Skills,
				Ctx:    in.Ctx,
			})
		}
	}

	// prompt <text> or p <text> — same engine as p(...)
	in.RegisterBuiltin("prompt", func(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
		if len(args) == 0 {
			return nil, fmt.Errorf("wrong # args: should be \"prompt text\"")
		}
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = a.String()
		}
		return in.RunPrompt(strings.Join(parts, " "), false, "")
	})
	in.RegisterBuiltin("p", in.Builtin("prompt"))

	compactFn := func(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
		n0, n1 := 0, 0
		err := in.WithChat(func(chat *[]*services.AIMessage) error {
			n0 = len(*chat)
			if n0 < 6 {
				return nil
			}
			model := in.Services.Config().Get("model")
			msgs, err := ai.CompactMessages(in.Ctx, in.Services.AI(), *chat, model)
			if err != nil {
				return err
			}
			*chat = msgs
			n1 = len(*chat)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if n0 < 6 {
			in.Services.IO().Println("nothing to compact")
			return core.NewNull(), nil
		}
		in.Services.IO().Printf("compacted %d → %d messages\n", n0, n1)
		return core.NewInt(int64(n1)), nil
	}
	in.RegisterBuiltin(".compact", compactFn)
	in.RegisterBuiltin("compact", compactFn)

	// agent <goal> (autonomous ReAct feedback loop grounded in environment feedback)
	in.RegisterBuiltin("agent", func(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
		if len(args) == 0 {
			return nil, fmt.Errorf("wrong # args: should be \"agent goal\"")
		}
		goalParts := make([]string, len(args))
		for i, a := range args {
			goalParts[i] = a.String()
		}
		return in.RunPrompt(strings.Join(goalParts, " "), false, "")
	})

	// tool <name> <params> <body>
	in.RegisterBuiltin("tool", func(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
		if len(args) < 3 {
			return nil, fmt.Errorf("wrong # args: should be \"tool name params body\"")
		}
		name := args[0].String()
		paramStr := strings.Trim(args[1].String(), "()")
		body := args[2].String()
		paramsList := strings.Fields(paramStr)
		paramSchema := make(map[string]interface{}, len(paramsList))
		for _, p := range paramsList {
			paramSchema[p] = "string"
		}

		// Register proc in interpreter
		in.RegisterProc(name, &interp.ProcDef{
			Name:   name,
			Params: paramsList,
			Body:   body,
		})

		// Also register in AI service as callable tool
		in.Services.AI().RegisterTool(name, fmt.Sprintf("User defined tool: %s", name), paramSchema, func(argMap map[string]interface{}) (*core.Value, error) {
			procArgs := make([]*core.Value, len(paramsList))
			for i, p := range paramsList {
				if val, exists := argMap[p]; exists {
					procArgs[i] = core.FromNative(val)
				} else {
					procArgs[i] = core.NewNull()
				}
			}
			proc, _ := in.LookupProc(name)
			return in.CallProc(proc, procArgs)
		})

		return core.NewNull(), nil
	})

	registerSkillBuiltins(in)
	registerMCPBuiltin(in)

	// ai_config ?<key>? ?<value>?
	in.RegisterBuiltin("ai_config", func(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
		if len(args) == 0 {
			all := in.Services.Config().GetAll()
			for k, v := range all {
				in.Services.IO().Printf("%s = %s\n", k, v)
			}
			return core.NewNull(), nil
		}

		if len(args) == 1 {
			k := args[0].String()
			v := in.Services.Config().Get(k)
			return core.NewString(v), nil
		}

		k := args[0].String()
		v := args[1].String()
		in.Services.Config().Set(k, v)
		return core.NewString(v), nil
	})

	// tools (list registered tools)
	in.RegisterBuiltin("tools", func(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
		tools := in.Services.AI().ListTools()
		items := make([]*core.Value, len(tools))
		for i, tc := range tools {
			items[i] = core.NewToolCall(tc)
			in.Services.IO().Printf("  - %s\n", tc.Name)
		}
		return core.NewList(items...), nil
	})
}
