package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"runtime"
	"strings"
	"syscall"
	"time"
)

//go:embed all:web
var embeddedWeb embed.FS

var version = "0.1.0-dev"

const (
	defaultPort = 47173
	healthPath  = "/__gtt_health"
	appID       = "guitar-tab-trainer"
)

type healthResponse struct {
	App     string `json:"app"`
	Version string `json:"version"`
}

var explicitMimeTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".wasm":  "application/wasm",
	".sf2":   "application/octet-stream",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".eot":   "application/vnd.ms-fontobject",
	".png":   "image/png",
	".ico":   "image/x-icon",
}

func contentTypeFor(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if ct, ok := explicitMimeTypes[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func newHandler(webFS fs.FS, appVersion string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}

		if r.URL.Path == healthPath {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_ = json.NewEncoder(w).Encode(healthResponse{
				App:     appID,
				Version: appVersion,
			})
			return
		}

		cleanPath := path.Clean("/" + r.URL.Path)
		relPath := strings.TrimPrefix(cleanPath, "/")
		if relPath == "" {
			relPath = "index.html"
		}

		if path.Base(relPath) == ".gitkeep" {
			http.NotFound(w, r)
			return
		}

		if serveEmbeddedFile(w, r, webFS, relPath) {
			return
		}

		// Missing asset with an explicit file extension should return 404.
		if path.Ext(relPath) != "" {
			http.NotFound(w, r)
			return
		}

		// SPA fallback to index.html for extensionless routes.
		if !serveEmbeddedFile(w, r, webFS, "index.html") {
			http.Error(w, "Guitar Tab Trainer web bundle not embedded. Run pnpm build:launcher.", http.StatusServiceUnavailable)
		}
	})
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, webFS fs.FS, name string) bool {
	f, err := webFS.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}

	w.Header().Set("Content-Type", contentTypeFor(name))
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, info.Name(), info.ModTime(), rs)
		return true
	}

	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return true
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}

func isGttRunning(baseURL string) bool {
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get(baseURL + healthPath)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false
	}

	var payload healthResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.App == appID
}

func openBrowser(targetURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	case "darwin":
		cmd = exec.Command("open", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	return cmd.Start()
}

func main() {
	port := flag.Int("port", defaultPort, "Localhost port to bind (127.0.0.1)")
	noOpen := flag.Bool("no-open", false, "Do not automatically open the default browser")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("Guitar Tab Trainer v%s\n", version)
		return
	}

	if *port < 1 || *port > 65535 {
		fmt.Fprintf(os.Stderr, "Invalid port: %d (expected 1-65535)\n", *port)
		os.Exit(1)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	baseURL := fmt.Sprintf("http://%s", addr)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		if isGttRunning(baseURL) {
			fmt.Printf("Guitar Tab Trainer is already running at %s\n", baseURL)
			if !*noOpen {
				_ = openBrowser(baseURL)
			}
			return
		}
		fmt.Fprintf(os.Stderr, "Could not listen on %s: %v\n", addr, err)
		fmt.Fprintf(os.Stderr, "Try another port with: --port %d\n", *port+1)
		os.Exit(1)
	}

	webFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize embedded web assets: %v\n", err)
		os.Exit(1)
	}

	server := &http.Server{
		Handler:           newHandler(webFS, version),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	fmt.Printf("Guitar Tab Trainer v%s\n", version)
	fmt.Printf("Running locally at %s\n", baseURL)
	fmt.Println("Press Ctrl+C (or close this window) to stop.")

	if !*noOpen {
		if err := openBrowser(baseURL); err != nil {
			fmt.Printf("Open your browser manually at: %s\n", baseURL)
		}
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			fmt.Fprintf(os.Stderr, "Server error: %v\n", serveErr)
			os.Exit(1)
		}
	case <-sigCh:
		fmt.Println("\nShutting down...")
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}
}
