package interp

import (
	"io"
	"pcl/pkg/core"
	"pcl/pkg/p"
	"strconv"
)

// RunPrompt is the PCL adapter for pkg/p: p(...), p!(...), prompt, p, and agent.
func (in *Interpreter) RunPrompt(promptText string, stream bool, promptOpt string) (*core.Value, error) {
	opts := p.DefaultOptions()
	opts.Prompt = promptText
	opts.Chat = &in.Chat
	if in.Services != nil && in.Services.Config() != nil {
		opts.Model = in.Services.Config().Get("model")
		if tempStr := in.Services.Config().Get("temperature"); tempStr != "" {
			if t, err := strconv.ParseFloat(tempStr, 64); err == nil {
				opts.Temperature = t
			}
		}
	}
	opts.SystemPrompt = in.EffectiveSystemPrompt()
	if sw := in.streamDest(stream); sw != nil {
		opts.StreamWriter = sw
	}
	if promptOpt != "" {
		optVal, optErr := in.parseArrayOrDictLiteral(promptOpt)
		if optErr == nil && optVal.Type() == core.TypeDict {
			opts.ApplyDict(optVal.DictVal)
		}
	}

	resp, err := p.FromLocator(in.Services, in).Run(in.Ctx, opts)
	if err != nil {
		return nil, err
	}
	return in.setLast(core.NewResponse(resp)), nil
}

func (in *Interpreter) streamDest(explicit bool) io.Writer {
	if in.StreamWriter != nil {
		return in.StreamWriter
	}
	if explicit && in.Services != nil && in.Services.IO() != nil {
		return in.Services.IO().Stdout()
	}
	return nil
}
