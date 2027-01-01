// Pod Invaders: a multiplayer shooter whose enemies are real Kubernetes pods.
//
//	pod-invaders serve    game server (default)
//	pod-invaders target   enemy pod: answers its probe and waits to be deleted
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/KuberneFreeze/kube-app/game/internal/game"
	"github.com/KuberneFreeze/kube-app/game/web"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "serve":
		err = serve(ctx)
	case "target":
		err = target(ctx)
	default:
		err = fmt.Errorf("unknown command %q (serve or target)", command)
	}
	if err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func serve(ctx context.Context) error {
	hostname, _ := os.Hostname()
	server := game.ServerInfo{Name: env("POD_NAME", hostname), Node: env("NODE_NAME", "local")}

	store, err := game.NewStore(ctx, env("VALKEY_ADDR", "localhost:6379"))
	if err != nil {
		return err
	}
	defer store.Close()

	var fleet game.Fleet
	switch kind := env("FLEET", "kube"); kind {
	case "kube":
		fleet, err = game.NewKubeFleet(env("ARENA_NAMESPACE", "arena"))
	case "fake":
		fleet = game.NewFakeFleet(12)
	default:
		err = fmt.Errorf("unknown FLEET %q (kube or fake)", kind)
	}
	if err != nil {
		return err
	}

	hub := game.NewHub(store, fleet, server)
	handlers := game.NewHandlers(hub, web.Files, env("PUBLIC_URL", "http://localhost:8080"))
	slog.Info("starting", "version", version, "server", server.Name, "node", server.Node)

	// Three ports, so that the ingress can protect the big screen with a login
	// and never expose the metrics.
	listeners := []*http.Server{
		newServer(env("PLAYER_ADDR", ":8080"), handlers.Player()),
		newServer(env("SCREEN_ADDR", ":8081"), handlers.Screen()),
		newServer(env("METRICS_ADDR", ":9090"), handlers.Internal()),
	}
	failed := make(chan error, len(listeners)+1)
	for _, listener := range listeners {
		go func() {
			if err := listener.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				failed <- err
			}
		}()
	}
	// The hub stops first: it asks the players to reconnect to another server.
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := hub.Run(ctx); err != nil {
			failed <- err
		}
	}()

	select {
	case err = <-failed:
	case <-done:
	}
	// Shutdown does not wait for the WebSockets: leave them the time to say
	// goodbye, so that the players reconnect at once.
	time.Sleep(300 * time.Millisecond)
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, listener := range listeners {
		_ = listener.Shutdown(shutdown)
	}
	return err
}

func target(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	server := newServer(":8080", mux)
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
}
