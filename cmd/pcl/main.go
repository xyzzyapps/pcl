package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"pcl/pkg/ai"
	"pcl/pkg/builtins"
	"pcl/pkg/core"
	"pcl/pkg/harness"
	"pcl/pkg/interp"
	"pcl/pkg/repl"
	"pcl/pkg/services"
)

const Version = "0.1.0"

func main() {
	os.Exit(run())
}

// run is the real entry point. It returns the exit code instead of calling
// os.Exit so deferred cleanup (MCP sessions, …) runs on every path.
func run() int {
	cmdFlag := flag.String("c", "", "Execute inline command string and exit")
	versionFlag := flag.Bool("v", false, "Show version")
	debugFlag := flag.Bool("d", false, "Enable debug logging")
	mockAIFlag := flag.Bool("mock-ai", false, "Use offline mock AI client")
	configPathFlag := flag.String("config", "", "Path to config.pcl file")
	tuiFlag := flag.Bool("tui", false, "Force the full-screen lively shell")
	classicFlag := flag.Bool("classic", false, "Force the classic readline REPL")
	dumpFramesFlag := flag.Int("dump-frames", 0, "Render N harness frames to stdout and exit (debug)")
	dumpSpriteFlag := flag.String("dump-sprite", "", "Write a PNG preview of the character sprites and exit (debug)")
	spriteColsFlag := flag.Int("sprite-cols", 0, "Character width in terminal cells (default 6)")
	sheetFlag := flag.String("sheet", "", "Character sprite sheet (default kenney)")

	flag.Parse()

	if *versionFlag {
		fmt.Printf("PCL (Prompt Command Language) version %s\nCopyright (C) 2026 Xyzzy Apps <xyzzyapps@gmail.com>\nLicense: PolyForm Noncommercial 1.0.0\nhttps://polyformproject.org/licenses/noncommercial/1.0.0\n", Version)
		return 0
	}

	if *debugFlag {
		core.SetGlobalLogLevel(core.LevelDebug)
	} else {
		core.SetGlobalLogLevel(core.LevelWarn)
	}

	// Initialize Services
	loc := services.GetLocator()

	if *mockAIFlag {
		loc.SetAI(ai.NewMockAIClient())
	} else {
		client := ai.NewGeminiAIClient("")
		client.SetConfig(loc.Config())
		loc.SetAI(client)
	}

	// Create Interpreter and register all builtins
	in := interp.NewInterpreter(context.Background(), loc)
	builtins.RegisterAll(in)

	// Load configuration file if present (config.pcl, ~/.pclrc, or --config)
	if _, err := builtins.LoadConfigFile(in, *configPathFlag); err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
	}
	builtins.Boot(in)
	defer in.MCP.Close(in.Services.AI())

	// 1. If -c provided, run inline command
	if *cmdFlag != "" {
		val, err := in.Eval(*cmdFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		if val != nil && val.Type() != core.TypeNull {
			fmt.Println(val.String())
		}
		return 0
	}

	// 2. If positional arguments provided, run script file
	args := flag.Args()
	if len(args) > 0 {
		scriptPath := args[0]
		data, err := loc.FS().ReadFile(scriptPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading script '%s': %v\n", scriptPath, err)
			return 1
		}

		// Pass script arguments in $argv
		argvItems := make([]*core.Value, len(args)-1)
		for i, a := range args[1:] {
			argvItems[i] = core.NewString(a)
		}
		in.Scope.Set("argv", core.NewList(argvItems...))
		in.Scope.Set("argc", core.NewInt(int64(len(argvItems))))

		if _, err = in.Eval(string(data)); err != nil {
			fmt.Fprintf(os.Stderr, "Runtime Error: %v\n", err)
			return 1
		}
		return 0
	}

	// 3. Otherwise start an interactive session: the lively shell by default
	// when attached to a terminal, or the classic readline REPL otherwise.
	if *dumpSpriteFlag != "" {
		if err := harness.DumpSprite(*dumpSpriteFlag, *spriteColsFlag, 8); err != nil {
			fmt.Fprintf(os.Stderr, "DumpSprite Error: %v\n", err)
			return 1
		}
		return 0
	}

	if *dumpFramesFlag > 0 {
		err := harness.Dump(harness.Options{Base: in, Version: Version, CharCols: *spriteColsFlag, Sheet: *sheetFlag}, 100, 30, *dumpFramesFlag, os.Stdout)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Dump Error: %v\n", err)
			return 1
		}
		return 0
	}

	useTUI := *tuiFlag || (!*classicFlag && isTerminal(os.Stdin) && isTerminal(os.Stdout))
	if useTUI {
		if err := harness.Run(harness.Options{Base: in, Version: Version, CharCols: *spriteColsFlag, Sheet: *sheetFlag}); err != nil {
			fmt.Fprintf(os.Stderr, "Harness Error: %v\n", err)
			return 1
		}
		return 0
	}

	replApp := repl.NewREPL(in)
	if err := replApp.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "REPL Error: %v\n", err)
		return 1
	}
	return 0
}

// isTerminal reports whether f is attached to a character device (a console).
func isTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
