package p_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pcl/pkg/ai"
	"pcl/pkg/core"
	"pcl/pkg/p"
	"pcl/pkg/services"
)

func TestHostRunWithoutInterpreter(t *testing.T) {
	loc := services.NewServiceLocator()
	mock := ai.NewMockAIClient()
	loc.SetAI(mock)

	p.RegisterDefaultTools(mock, p.Env{FS: loc.FS(), Ctx: context.Background()})
	host := p.FromLocator(loc, nil)

	resp, err := host.Run(context.Background(), p.Options{
		Prompt:      "hello there",
		FollowTools: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil || resp.Text == "" {
		t.Fatal("expected response text")
	}
}

func TestHostSingleShotSkipsToolLoop(t *testing.T) {
	loc := services.NewServiceLocator()
	mock := ai.NewMockAIClient()
	loc.SetAI(mock)
	p.RegisterDefaultTools(mock, p.Env{FS: loc.FS(), Ctx: context.Background()})

	opts := p.DefaultOptions()
	opts.Prompt = "fix the repo"
	opts.FollowTools = false
	resp, err := p.FromLocator(loc, nil).Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil || resp.Text == "" {
		t.Fatal("expected single-shot text")
	}
	if len(resp.Steps) != 0 {
		t.Fatalf("single-shot should not record agent steps, got %d", len(resp.Steps))
	}
}

func TestDefaultToolsReadWriteFile(t *testing.T) {
	loc := services.NewServiceLocator()
	mock := ai.NewMockAIClient()
	loc.SetAI(mock)
	p.RegisterDefaultTools(mock, p.Env{FS: loc.FS(), Ctx: context.Background()})

	exec := p.ServiceExecutor{AI: mock}
	path := filepath.ToSlash(filepath.Join(t.TempDir(), "out.txt"))
	val, err := exec.ExecuteToolCall(&core.ToolCall{
		Name:      "write_file",
		Arguments: map[string]interface{}{"path": path, "content": "from p lib"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if val == nil || !strings.Contains(val.String(), "Successfully wrote") {
		t.Fatalf("write_file: %v", val)
	}
	got, err := exec.ExecuteToolCall(&core.ToolCall{
		Name:      "read_file",
		Arguments: map[string]interface{}{"path": path},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "from p lib" {
		t.Fatalf("read_file: %q", got.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "from p lib" {
		t.Fatalf("disk: %q %v", data, err)
	}
}

func TestApplyDictDisablesAgent(t *testing.T) {
	opts := p.DefaultOptions()
	opts.ApplyDict(map[string]*core.Value{
		"agent":     core.NewBool(false),
		"max_turns": core.NewInt(3),
	})
	if opts.FollowTools {
		t.Fatal("expected FollowTools false")
	}
	if opts.MaxTurns != 3 {
		t.Fatalf("max_turns=%d", opts.MaxTurns)
	}
}
