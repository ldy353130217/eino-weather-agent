package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"eino-weather-agent/internal/agent"
	"eino-weather-agent/internal/weather"
	"eino-weather-agent/internal/web"
)

func main() {
	ctx := context.Background()
	weatherClient := weather.NewClient()
	agentSvc, err := agent.NewService(ctx, agent.ConfigFromEnv(), weatherClient)
	if err != nil {
		slog.Error("create agent", "error", err)
		os.Exit(1)
	}

	server, err := web.NewServer(agentSvc, weatherClient)
	if err != nil {
		slog.Error("create web server", "error", err)
		os.Exit(1)
	}

	addr := strings.TrimSpace(os.Getenv("APP_ADDR"))
	if addr == "" {
		addr = ":8080"
	}
	slog.Info("weather agent listening", "addr", addr, "model", agent.ConfigFromEnv().Model)
	if err := http.ListenAndServe(addr, server.Handler()); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
