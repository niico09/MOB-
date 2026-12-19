// Package web serves MOB's local web UI and its JSON API.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mob/internal/bot"
	"mob/internal/bus"
	"mob/internal/process"
)

const maxRequestBody = 1 << 20

//go:embed static
var staticFiles embed.FS

// Deps are the external services used by the web server.
type Deps struct {
	Root     string
	Getenv   func(string) string
	Runner   process.Runner
	LookPath func(string) (string, error)
}

type server struct {
	root      string
	getenv    func(string) string
	runner    process.Runner
	lookPath  func(string) (string, error)
	globalDir string
	log       *lockedLog
	index     []byte

	sessionsMu sync.Mutex
	sessions   map[sessionKey]*sessionEntry
	sendMu     sync.Mutex
}

// Handler builds the local UI handler. Root is made absolute once so every
// provider and project operation uses the same working directory.
func Handler(d Deps) (http.Handler, error) {
	if d.Root == "" {
		d.Root = "."
	}
	root, err := filepath.Abs(d.Root)
	if err != nil {
		return nil, fmt.Errorf("web root: %w", err)
	}
	if d.Getenv == nil {
		d.Getenv = os.Getenv
	}
	if d.Runner == nil {
		return nil, errors.New("web: runner is nil")
	}
	globalDir := d.Getenv("MOB_GLOBAL_DIR")
	if globalDir == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("web global directory: %w", err)
		}
		globalDir = filepath.Join(configDir, "mob")
	}
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, fmt.Errorf("web static files: %w", err)
	}
	index, err := fs.ReadFile(static, "index.html")
	if err != nil {
		return nil, fmt.Errorf("web index: %w", err)
	}
	s := &server{
		root:      root,
		getenv:    d.Getenv,
		runner:    d.Runner,
		lookPath:  d.LookPath,
		globalDir: globalDir,
		log:       &lockedLog{log: bus.NewJSONLLog(filepath.Join(root, filepath.FromSlash(bus.LogPath)))},
		index:     index,
		sessions:  map[sessionKey]*sessionEntry{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/overview", s.handleOverview)
	mux.HandleFunc("/api/bot", s.handleBot)
	mux.HandleFunc("/api/chat", s.handleChat)
	mux.HandleFunc("/api/chat/reset", s.handleChatReset)
	mux.HandleFunc("/api/arm", s.handleArm)
	mux.HandleFunc("/api/projects", s.handleProjects)
	mux.HandleFunc("/api/messages", s.handleMessages)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("/", s.handleStatic)
	return recoverPanics(guardRequests(mux)), nil
}

// guardRequests rejects cross-origin, DNS-rebinding and non-JSON calls so
// other local pages cannot drive the mutating API of the loopback listener.
func guardRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "forbidden host")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin := r.Header.Get("Origin")
			if origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
				writeError(w, http.StatusForbidden, "forbidden origin")
				return
			}
			if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
				writeError(w, http.StatusForbidden, "forbidden site")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func loopbackHost(host string) bool {
	h := host
	if hostname, _, err := net.SplitHostPort(host); err == nil {
		h = hostname
	}
	h = strings.Trim(h, "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(s.index))
}

// lockedLog keeps each log read or append exclusive, so a reader never
// observes a partial JSONL append while a delivery holds no lock itself.
type lockedLog struct {
	mu  sync.RWMutex
	log *bus.JSONLLog
}

func (l *lockedLog) Append(e bus.Envelope) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.log.Append(e)
}

func (l *lockedLog) Read(f bus.Filter) ([]bus.Envelope, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.log.Read(f)
}

// Serve listens on addr, prints its URL once, and serves until ctx is done.
// Only loopback addresses are accepted so the console stays local.
func Serve(ctx context.Context, d Deps, addr string, out io.Writer) error {
	if !loopbackHost(addr) {
		return fmt.Errorf("web: listen address %q must be loopback", addr)
	}
	h, err := Handler(d)
	if err != nil {
		return err
	}
	if out == nil {
		out = io.Discard
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "http://%s\n", listener.Addr()); err != nil {
		_ = listener.Close()
		return err
	}
	srv := &http.Server{Handler: h}
	serveDone := make(chan error, 1)
	go func() { serveDone <- srv.Serve(listener) }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			<-serveDone
			return err
		}
		if err := <-serveDone; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case err := <-serveDone:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *server) resolver() (*bot.Resolver, error) {
	tree, err := bot.Scan(os.DirFS(s.root))
	if err != nil {
		return nil, err
	}
	global, _, err := s.globalScope()
	if err != nil {
		return nil, err
	}
	return bot.NewResolver(tree, global)
}

func (s *server) globalScope() (bot.GlobalScope, bool, error) {
	info, err := os.Stat(s.globalDir)
	if err != nil || !info.IsDir() {
		return bot.GlobalScope{}, false, nil
	}
	global, err := bot.LoadGlobal(os.DirFS(s.globalDir))
	return global, true, err
}

func cleanBotPath(p string) string {
	return path.Clean(filepath.ToSlash(p))
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	return false
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("content type must be application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return errors.New("invalid JSON body")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("invalid JSON body")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeResolutionError(w http.ResponseWriter, err error) {
	if errors.Is(err, bot.ErrBotNotFound) {
		writeError(w, http.StatusNotFound, bot.ErrBotNotFound.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func commandLine(c process.Command) string {
	return strings.Join(append([]string{c.Name}, c.Args...), " ")
}

func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
