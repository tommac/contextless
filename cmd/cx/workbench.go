package main

import (
	"context"
	"fmt"
	"os"

	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/engine"
	"github.com/tommac/contextless/internal/ui"
)

func workbenchDemo(ctx context.Context) error {
	root, err := os.MkdirTemp("", "cx-workbench-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)

	cfg := config.Default()
	cfg.Root = root
	e, err := engine.Create(cfg, "demo", "Living Answers demo", "Explore how a source correction affects saved answers")
	if err != nil {
		return err
	}
	defer e.Close()
	if err := e.SeedWorkbenchDemo(); err != nil {
		return err
	}
	return ui.ServeDemo(ctx, e, func(url string) {
		fmt.Printf("Open %s (Ctrl-C to stop)\n", url)
	})
}
