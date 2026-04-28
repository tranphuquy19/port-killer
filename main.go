package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed all:web
var webFS embed.FS

var version = "dev"

func main() {
	bind := flag.String("bind", "127.0.0.1:7777", "listen address (host:port). Alias: -addr")
	flag.StringVar(bind, "addr", "127.0.0.1:7777", "alias for --bind")

	interactive := flag.Bool("interactive", false, "run an interactive console instead of the web UI")
	flag.BoolVar(interactive, "i", false, "shorthand for --interactive")

	openBrowserFlag := flag.Bool("open", true, "open browser on start (web mode only)")
	showVersion := flag.Bool("version", false, "print version and exit")

	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintf(out, "port-killer %s (%s/%s) — find & kill the process holding a port\n\n",
			version, runtime.GOOS, runtime.GOARCH)
		fmt.Fprintf(out, "Usage:\n  port-killer [flags]\n\nFlags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(out, "\nExamples:\n")
		fmt.Fprintf(out, "  port-killer                          # web UI on 127.0.0.1:7777\n")
		fmt.Fprintf(out, "  port-killer --bind 0.0.0.0:9000      # web UI exposed on LAN\n")
		fmt.Fprintf(out, "  port-killer -i                       # interactive console\n")
	}
	flag.Parse()

	if *showVersion {
		fmt.Printf("%s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	if *interactive {
		if err := runInteractive(); err != nil {
			log.Fatal(err)
		}
		return
	}

	runWeb(*bind, *openBrowserFlag)
}

func runWeb(bind string, openBrowserFlag bool) {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embed: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/lookup", handleLookup)
	mux.HandleFunc("/api/kill", handleKill)
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"version": version,
			"os":      runtime.GOOS,
			"arch":    runtime.GOARCH,
		})
	})

	srv := &http.Server{
		Addr:              bind,
		Handler:           logMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	url := "http://" + bind
	if strings.HasPrefix(bind, "0.0.0.0:") {
		url = "http://127.0.0.1:" + strings.TrimPrefix(bind, "0.0.0.0:")
	}
	fmt.Printf("port-killer %s (%s/%s) — %s\n", version, runtime.GOOS, runtime.GOARCH, url)

	if openBrowserFlag {
		go openInBrowser(url)
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func handleLookup(w http.ResponseWriter, r *http.Request) {
	portStr := strings.TrimSpace(r.URL.Query().Get("port"))
	port := 0
	if portStr != "" {
		p, err := strconv.Atoi(portStr)
		if err != nil || p < 0 || p > 65535 {
			writeJSON(w, 400, map[string]string{"error": "invalid port"})
			return
		}
		port = p
	}
	procs, err := FindProcessesOnPort(port)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, procs)
}

func handleKill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		PID   int  `json:"pid"`
		Force bool `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid body: " + err.Error()})
		return
	}
	if req.PID <= 1 {
		writeJSON(w, 400, map[string]string{"error": "refusing to signal pid <= 1"})
		return
	}
	if err := KillPID(req.PID, req.Force); err != nil {
		status := 500
		// On unix the underlying errno bubbles up; on Windows we get a
		// taskkill error and these checks simply fall through.
		if errors.Is(err, syscall.EPERM) {
			status = 403
		} else if errors.Is(err, syscall.ESRCH) {
			status = 404
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":     true,
		"pid":    req.PID,
		"action": SignalName(req.Force),
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func logMiddleware(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		log.Printf("%-6s %s (%s)", r.Method, r.URL.RequestURI(), time.Since(start))
	})
}

func openInBrowser(url string) {
	time.Sleep(250 * time.Millisecond)
	switch runtime.GOOS {
	case "linux":
		_ = exec.Command("xdg-open", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
}
