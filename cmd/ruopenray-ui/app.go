package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	rsystem "github.com/AceAsket/RuOpenRay/internal/system"
)

func cliCommandIsReadOnly(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "help", "-h", "--help", "version", "-v", "--version", "status", "diagnostics", "diag":
		return true
	}
	return false
}

func main() {
	// The independent updater must not depend on a working config or API lock.
	if len(os.Args) > 2 && os.Args[1] == "--app-update-watchdog" {
		os.Exit(runAppUpdateWatchdog(os.Args[2]))
	}
	if len(os.Args) > 1 && os.Args[1] == "--self-check" {
		if panelSelfCheck(embeddedFiles) != nil {
			os.Exit(1)
		}
		printJSON(map[string]any{"ok": true, "version": appVersion})
		return
	}
	cfg := loadAppConfig()
	state := &serverState{cfg: cfg, sessions: map[string]bool{}, started: time.Now(), systemSampler: rsystem.NewSampler()}
	if len(os.Args) == 1 || os.Args[1] == "serve" {
		unlock, err := state.beginMutation()
		if err != nil {
			log.Fatal(err)
		}
		if err := state.migrateSubscriptionURLs(); err != nil {
			log.Print("Не удалось защитить URL подписок. Исходный файл сохранён.")
		}
		if err := state.migrateInstalledCore(); err != nil {
			log.Print("Не удалось перенести настройки Xray. Проверьте конфигурацию в панели.")
		}
		unlock()
	}
	if len(os.Args) > 1 && os.Args[1] != "serve" && !cliCommandIsReadOnly(os.Args[1]) {
		unlock, err := state.beginMutation()
		if err != nil {
			log.Fatal(err)
		}
		defer unlock()
	}
	var dataErr error
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		dataErr = state.ensureMaintenanceDirs()
	} else {
		dataErr = state.ensureData()
	}
	if dataErr != nil {
		log.Fatal(dataErr)
	}
	if len(os.Args) == 1 || os.Args[1] == "serve" {
		if err := state.ensureInitialPassword(); err != nil {
			log.Fatal(err)
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "--firewall-reload" {
		payload := state.reloadFirewall()
		body, _ := json.Marshal(payload)
		fmt.Println(string(body))
		if payload["ok"] != true {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--firewall-disable" {
		payload := state.disableFirewall()
		body, _ := json.Marshal(payload)
		fmt.Println(string(body))
		if payload["ok"] != true {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--geo-update-scheduled" {
		payload := state.runScheduledGeoUpdate()
		body, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(body))
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--b4-direct-restore" {
		state.restoreB4Direct()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--route-presets-update-scheduled" {
		payload := state.runScheduledRoutePresetSourceUpdate()
		body, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(body))
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--subscriptions-update-scheduled" {
		payload := state.runScheduledSubscriptionUpdate()
		body, _ := json.MarshalIndent(payload, "", "  ")
		fmt.Println(string(body))
		return
	}
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		os.Exit(state.runCLI(os.Args[1:]))
	}
	state.migratePlaintextPasswordToHash()
	cleanupOrphanedFirewallCandidates(cfg.DataDir, time.Hour)
	stopCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	state.stopping = stopCtx.Done()
	state.startLogMaintenance()
	state.startP2PUDPGuard()
	state.startFlightRecorder()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", state.handleAPI)
	mux.HandleFunc("/", state.handleStatic)
	addr := net.JoinHostPort(strings.Trim(cfg.Host, "[]"), cfg.Port)
	tlsCfg, certPath, _, tlsErr := ensureServerTLSConfig(cfg)
	if tlsErr != nil {
		log.Fatal(tlsErr)
	}
	if tlsCfg != nil {
		log.Printf("RuOpenRay UI слушает https://%s (TLS cert: %s)", addr, certPath)
	} else {
		log.Printf("RuOpenRay UI слушает http://%s", addr)
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		TLSConfig:         tlsCfg,
		TLSNextProto:      map[string]func(*http.Server, *tls.Conn, http.Handler){},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}

	go state.maintainB4Direct(stopCtx)
	state.startFailoverWatchdog(stopCtx)
	go state.monitorXrayFD(stopCtx)
	go func() {
		<-stopCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("Ошибка плавной остановки HTTP-сервера: %v", err)
		}
	}()
	ln, listenErr := net.Listen("tcp", addr)
	if listenErr != nil {
		log.Fatal(listenErr)
	}
	if tlsCfg != nil {
		ln = tls.NewListener(ln, tlsCfg)
	}
	serveErr := server.Serve(ln)
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		log.Fatal(serveErr)
	}
}
