package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"pcl/pkg/ai"
	"pcl/pkg/builtins"
	"pcl/pkg/interp"
	"pcl/pkg/p"
	"pcl/pkg/services"
)

func TestLoadConfigFileAppliesAIConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.pcl")
	body := "ai_config model \"from-file\"\nai_config temperature 0.2\nai_config system_prompt \"cfg system\"\n"
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}

	loc := services.NewServiceLocator()
	loc.SetAI(ai.NewMockAIClient())
	in := interp.NewInterpreter(context.Background(), loc)
	builtins.RegisterAll(in)

	got, err := builtins.LoadConfigFile(in, path)
	if err != nil {
		t.Fatal(err)
	}
	if got != path {
		t.Fatalf("path=%q", got)
	}
	if loc.Config().Get("model") != "from-file" {
		t.Fatalf("model=%q", loc.Config().Get("model"))
	}
	if loc.Config().Get("temperature") != "0.2" {
		t.Fatalf("temperature=%q", loc.Config().Get("temperature"))
	}
	if loc.Config().Get("system_prompt") != "cfg system" {
		t.Fatalf("system_prompt=%q", loc.Config().Get("system_prompt"))
	}

	resp, err := p.FromLocator(loc, in).Run(context.Background(), p.Options{
		Prompt:      "hello there",
		FollowTools: false,
		Chat:        &in.Chat,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp == nil || resp.Model != "from-file" {
		t.Fatalf("run used model %q, want from-file", resp.Model)
	}
}

func TestLoadConfigFileMissingExplicit(t *testing.T) {
	loc := services.NewServiceLocator()
	loc.SetAI(ai.NewMockAIClient())
	in := interp.NewInterpreter(context.Background(), loc)
	builtins.RegisterAll(in)
	_, err := builtins.LoadConfigFile(in, filepath.Join(t.TempDir(), "no-such.pcl"))
	if err == nil {
		t.Fatal("expected error for missing --config path")
	}
}
