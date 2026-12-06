package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"astralhub.local/astralhub/internal/console"
)

var (
	version        = "dev"
	errUpdaterExit = errors.New("exit for updater handoff")
)

const exitCodeUpdaterHandoff = 42

func main() {
	if err := run(); err != nil {
		if errors.Is(err, errUpdaterExit) {
			os.Exit(exitCodeUpdaterHandoff)
		}
		log.Fatal(err)
	}
}

func run() error {
	perUser, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	defaultPort := 18768
	if value := os.Getenv("ASTRALHUB_PORT"); value != "" {
		defaultPort, err = strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("invalid ASTRALHUB_PORT: %w", err)
		}
	}
	port := flag.Int("port", defaultPort, "loopback HTTP port")
	data := flag.String("data-dir", envDefault("ASTRALHUB_DATA_DIR", filepath.Join(perUser, "app.astralhub.desktop")), "AstralHub data directory")
	legacy := flag.String("legacy-state", envDefault("ASTRALHUB_LEGACY_STATE", filepath.Join(perUser, "Yotta", "wuwa-console-state.json")), "state to import at first startup")
	defaultCompanionPort, err := strconv.Atoi(envDefault("ASTRALHUB_WUWA_PORT", "18766"))
	if err != nil {
		return fmt.Errorf("invalid ASTRALHUB_WUWA_PORT: %w", err)
	}
	companionPort := flag.Int("companion-port", defaultCompanionPort, "WuWa Companion loopback port")
	parentStdin := flag.Bool("parent-stdin", false, "exit when the desktop closes stdin")
	flag.Parse()
	if *port < 1024 || *port > 65535 || *companionPort < 1024 || *companionPort > 65535 {
		return errors.New("ports must be between 1024 and 65535")
	}
	address := fmt.Sprintf("127.0.0.1:%d", *port)
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.MkdirAll(*data, 0700); err != nil {
		return err
	}
	lease, err := holdDataDirectory(filepath.Join(*data, "console.lock"))
	if err != nil {
		return fmt.Errorf("控台数据目录正在使用或无法锁定：%w", err)
	}
	defer lease.Close()

	hub, err := console.NewHub(filepath.Join(*data, "hub-state.json"), *legacy, version)
	if err != nil {
		return err
	}
	hub.SetDataDir(*data)
	baseURL := "http://" + address
	bridge := console.NewCompanion(hub, fmt.Sprintf("http://127.0.0.1:%d", *companionPort), baseURL)
	engine, err := newEngine(filepath.Join(*data, "engine.json"), hub)
	if err != nil {
		return err
	}
	hub.SetEngineRestart(engine.RestartAndWait)
	upd, err := newUpdater(filepath.Join(*data, "updater.json"), version, hub, engine)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	var updaterHandoff atomic.Bool
	upd.onInstallExit = func() {
		updaterHandoff.Store(true)
		cancel()
	}
	if *parentStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-AstralHub-Instance", os.Getenv("ASTRALHUB_INSTANCE"))
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "service": "astralhub-console", "version": version})
	})
	hub.RegisterRoutes(mux)
	engine.registerRoutes(mux)
	upd.registerRoutes(mux)
	bridge.RegisterRoutes(mux)
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if r.Host != address || (origin != "" && origin != baseURL) ||
			(r.URL.Path != "/" && (r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Sec-Fetch-Site") == "same-site")) {
			http.Error(w, "invalid loopback origin", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.URL.Path == "/" {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		}
		mux.ServeHTTP(w, r)
	})
	server := &http.Server{Handler: root, ReadHeaderTimeout: 5 * time.Second}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	go bridge.Run(ctx)
	go upd.runAutoCheck(ctx)
	go tailYottaLog(ctx, filepath.Join(*data, "yotta.log"), hub)
	engineDone := make(chan struct{})
	go func() {
		defer close(engineDone)
		engine.run(ctx)
	}()
	log.Printf("AstralHub %s · %s", version, baseURL)
	select {
	case <-ctx.Done():
	case err = <-served:
		cancel()
	}
	hub.Stop()
	shutdown, stopShutdown := context.WithTimeout(context.Background(), 2*time.Second)
	defer stopShutdown()
	if server.Shutdown(shutdown) != nil {
		_ = server.Close()
	}
	<-engineDone
	deadline := time.Now().Add(2 * time.Second)
	for !hub.Idle() && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if updaterHandoff.Load() {
		return errUpdaterExit
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func envDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
