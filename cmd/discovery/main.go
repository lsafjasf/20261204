package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"text/template"

	"tool-discovery/internal/mockreplay"
	"tool-discovery/internal/registry"
	"tool-discovery/internal/server"
	"tool-discovery/web"
)

func main() {
	registryPath := flag.String("registry", "data/registry.json", "tool registry JSON file")
	planDir := flag.String("plans", "data/plans", "directory for pending plan JSON files")
	addr := flag.String("addr", ":8080", "HTTP listen address")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	reg, err := registry.Load(*registryPath)
	if err != nil {
		logger.Error("load registry", "error", err)
		os.Exit(1)
	}

	tmpl, err := template.New("").Funcs(template.FuncMap{
		"join": strings.Join,
	}).ParseFS(web.TemplatesFS, "templates/*.html")
	if err != nil {
		logger.Error("parse templates", "error", err)
		os.Exit(1)
	}

	replayer := mockreplay.New(".")
	app := server.New(reg, replayer, *planDir, tmpl, logger)

	logger.Info("discovery server starting", "addr", *addr, "tools", len(reg.Tools))
	if err := http.ListenAndServe(*addr, app.Routes()); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
