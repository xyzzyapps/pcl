package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"pcl/pkg/ai"
	"pcl/pkg/builtins"
	"pcl/pkg/interp"
	"pcl/pkg/p"
	"pcl/pkg/repl"
	"pcl/pkg/services"
	"pcl/pkg/skills"
	"strings"
)

func main() {
	os.Exit(run())
}

// run is the real entry point. It returns the exit code instead of calling
// os.Exit so deferred cleanup (MCP sessions, signal handlers) runs on every
// path.
func run() int {
	noStream := flag.Bool("no-stream", false, "Wait for the full reply instead of streaming")
	_ = flag.Bool("s", true, "Stream tokens as they arrive (default; use --no-stream to disable)")
	_ = flag.Bool("stream", true, "Stream tokens as they arrive (default; use --no-stream to disable)")
	agentFlag := flag.Bool("agent", true, "Follow tool_calls until the model is done (default true)")
	maxTurns := flag.Int("max-turns", 50, "Maximum ReAct turns")
	modelFlag := flag.String("model", "", "Model name (default from config.pcl)")
	systemFlag := flag.String("system", "", "System prompt override")
	mockAIFlag := flag.Bool("mock-ai", false, "Use offline mock AI client")
	versionFlag := flag.Bool("v", false, "Show version")
	configPathFlag := flag.String("config", "", "Path to config.pcl file (default: ./config.pcl or ~/.pclrc)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: p [options] [prompt...]\n\n")
		fmt.Fprintf(os.Stderr, "Standalone prompt/agent. Same tools and config file as PCL p(...).\n")
		fmt.Fprintf(os.Stderr, "Reads config.pcl or ~/.pclrc (ai_config, export, mcp, tool, …).\n")
		fmt.Fprintf(os.Stderr, "Prompt is remaining args, or stdin if none. Build: go build -o p.exe ./cmd/p\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *versionFlag {
		fmt.Printf("p %s (PCL prompt command)\n", p.Version)
		return 0
	}

	prompt, err := readPrompt(flag.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if strings.TrimSpace(prompt) == "" {
		fmt.Fprintln(os.Stderr, "Error: empty prompt (pass args or pipe stdin)")
		return 1
	}

	repl.InitTerminal()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	loc := services.GetLocator()
	if *mockAIFlag {
		loc.SetAI(ai.NewMockAIClient())
	} else {
		client := ai.NewGeminiAIClient("")
		client.SetConfig(loc.Config())
		loc.SetAI(client)
	}

	in := interp.NewInterpreter(ctx, loc)
	builtins.RegisterAll(in)
	if _, err := builtins.LoadConfigFile(in, *configPathFlag); err != nil {
		if *configPathFlag != "" {
			fmt.Fprintf(os.Stderr, "Error loading config %s: %v\n", *configPathFlag, err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "Warning: config: %v\n", err)
	}
	builtins.Boot(in)
	defer in.MCP.Close(in.Services.AI())

	opts := p.DefaultOptions()
	opts.Prompt = prompt
	opts.FollowTools = *agentFlag
	opts.MaxTurns = *maxTurns
	opts.SystemPrompt = in.EffectiveSystemPrompt()
	if *systemFlag != "" {
		opts.SystemPrompt = skills.CatalogPrompt(*systemFlag, in.Skills.List())
	}
	if *modelFlag != "" {
		opts.Model = *modelFlag
	}
	if !*noStream {
		opts.StreamWriter = os.Stdout
		in.StreamWriter = os.Stdout
	}

	opts.Chat = &in.Chat
	resp, err := p.FromLocator(in.Services, in).Run(ctx, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if opts.StreamWriter == nil && resp != nil && resp.Text != "" {
		fmt.Println(resp.Text)
	}
	return 0
}

func readPrompt(args []string) (string, error) {
	if len(args) > 0 {
		return strings.Join(args, " "), nil
	}
	st, err := os.Stdin.Stat()
	if err != nil {
		return "", err
	}
	if st.Mode()&os.ModeCharDevice != 0 {
		return "", nil
	}
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}
