// Package main serves Shinpanda's local operator window.
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/session"
	"github.com/kevin-buckham/shinpanda/internal/startupcheck"
)

//go:embed status.html
var statusHTML string

type scan struct {
	dir     string
	enabled bool
	started time.Time
	done    chan struct{}
	report  startupcheck.Report
	elapsed time.Duration
}

func startCheck(dir string, enabled bool, check func(string) startupcheck.Report) *scan {
	s := &scan{dir: dir, enabled: enabled, started: time.Now(), done: make(chan struct{})}
	if !enabled {
		close(s.done)
		return s
	}
	go func() {
		defer close(s.done)
		s.report = check(dir)
		s.elapsed = time.Since(s.started)
	}()
	return s
}

func byteSize(n *uint64) string {
	if n == nil {
		return "Unavailable"
	}
	if *n < 1<<30 {
		return fmt.Sprintf("%.0f MiB", float64(*n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GiB", float64(*n)/(1<<30))
}

func millis(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}

var statusPage = template.Must(template.New("status").Funcs(template.FuncMap{
	"size": byteSize, "ms": millis,
	"typical": func(d []time.Duration) string {
		if len(d) == 0 {
			return "Unavailable"
		}
		sorted := slices.Sorted(slices.Values(d))
		mid := len(sorted) / 2
		if len(sorted)%2 == 0 {
			return millis(sorted[mid-1] + (sorted[mid]-sorted[mid-1])/2)
		}
		return millis(sorted[mid])
	},
}).Parse(statusHTML))

func medianDuration(d []time.Duration) (time.Duration, bool) {
	if len(d) == 0 {
		return 0, false
	}
	sorted := slices.Sorted(slices.Values(d))
	mid := len(sorted) / 2
	if len(sorted)%2 == 0 {
		return sorted[mid-1] + (sorted[mid]-sorted[mid-1])/2, true
	}
	return sorted[mid], true
}

func combineWarnings(s *scan) []string {
	var out []string
	if warn := removableMediaWarning(s.dir); warn != "" {
		out = append(out, warn)
	}
	select {
	case <-s.done:
		out = append(out, s.report.Warnings...)
	default:
	}
	return out
}

type statusJSON struct {
	Version              string   `json:"version"`
	DataDir              string   `json:"dataDir"`
	ConfigPath           string   `json:"configPath"`
	Enabled              bool     `json:"enabled"`
	Scanned              bool     `json:"scanned"`
	Pending              bool     `json:"pending"`
	Slow                 bool     `json:"slow"`
	ConfigError          string   `json:"configError,omitempty"`
	Warnings             []string `json:"warnings"`
	Reopened             bool     `json:"reopened"`
	PackVerified         bool     `json:"packVerified"`
	LANIPs               []string `json:"lanIPs,omitempty"`
	AvailableMemory      string   `json:"availableMemory"`
	AvailableDisk        string   `json:"availableDisk"`
	WriteSyncMedian      string   `json:"writeSyncMedian"`
	ScoreWrites          []string `json:"scoreWrites,omitempty"`
	Elapsed              string   `json:"elapsed"`
	WriteSyncSampleCount int      `json:"writeSyncSampleCount"`
}

func mountStatus(mux *http.ServeMux, s *scan, path string, prefs settings, configErr error, quit func(), hasActive ...func() bool) {
	var mu sync.Mutex
	snapshot := func() statusJSON {
		mu.Lock()
		v, err := prefs, configErr
		mu.Unlock()
		res := statusJSON{
			Version:         version,
			DataDir:         s.dir,
			ConfigPath:      path,
			Enabled:         v.StartupCheckEnabled,
			Scanned:         s.enabled,
			AvailableMemory: "Unavailable",
			AvailableDisk:   "Unavailable",
			WriteSyncMedian: "Unavailable",
			Warnings:        combineWarnings(s),
		}
		if err != nil {
			res.ConfigError = err.Error()
		}
		select {
		case <-s.done:
			res.Reopened = s.report.Reopened
			res.PackVerified = s.report.PackVerified
			res.LANIPs = s.report.LANIPs
			res.AvailableMemory = byteSize(s.report.AvailableMemoryBytes)
			res.AvailableDisk = byteSize(s.report.AvailableBytes)
			if med, ok := medianDuration(s.report.WriteSyncSamples); ok {
				res.WriteSyncMedian = millis(med)
			}
			res.WriteSyncSampleCount = len(s.report.WriteSyncSamples)
			for _, d := range s.report.ScoreWrites {
				res.ScoreWrites = append(res.ScoreWrites, millis(d))
			}
			res.Elapsed = millis(s.elapsed)
		default:
			res.Pending = true
			res.Slow = time.Since(s.started) >= 2*time.Second
		}
		return res
	}
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, _ *http.Request) {
		sendJSON(w, http.StatusOK, pingResponse{App: "shinpanda", Version: version, DataDir: canonicalDataDir(s.dir)})
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, _ *http.Request) {
		sendJSON(w, http.StatusOK, snapshot())
	})
	mux.HandleFunc("POST /api/status/settings", func(w http.ResponseWriter, r *http.Request) {
		type statusSettingsCmd struct {
			Action  string `json:"action"`
			Enabled *bool  `json:"enabled"`
		}
		body, ok := decodeJSONCommand[statusSettingsCmd](w, r)
		if !ok {
			return
		}
		mu.Lock()
		var writeErr error
		if body.Action == "reset" {
			v := defaultSettings()
			writeErr = resetSettings(path, v)
			if writeErr == nil {
				prefs = v
			}
			configErr = writeErr
		} else if body.Enabled != nil {
			v := settings{StartupCheckEnabled: *body.Enabled}
			writeErr = saveSettings(path, v)
			if writeErr == nil {
				prefs = v
			}
			configErr = writeErr
		} else {
			mu.Unlock()
			failure(w, http.StatusBadRequest, session.CodeValidation, "Choose enabled true/false or action reset.")
			return
		}
		mu.Unlock()
		status := http.StatusOK
		if writeErr != nil {
			status = http.StatusInternalServerError
		}
		sendJSON(w, status, snapshot())
	})
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		v, err := prefs, configErr
		mu.Unlock()
		view := struct {
			DataDir, ConfigPath             string
			Enabled, Scanned, Pending, Slow bool
			ConfigError                     error
			startupcheck.Report
			Elapsed time.Duration
		}{DataDir: s.dir, ConfigPath: path, Enabled: v.StartupCheckEnabled, Scanned: s.enabled, ConfigError: err}
		select {
		case <-s.done:
			view.Report = s.report
			view.Report.Warnings = combineWarnings(s)
			view.Elapsed = s.elapsed
		default:
			view.Pending = true
			view.Slow = time.Since(s.started) >= 2*time.Second
			if !view.Slow {
				w.Header().Set("Refresh", "1")
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := statusPage.Execute(w, view); err != nil {
			log.Printf("render status: %v", err)
		}
	})
	mux.HandleFunc("POST /settings", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid settings form.", http.StatusBadRequest)
			return
		}
		if r.PostForm.Get("action") == "reset" {
			v := defaultSettings()
			mu.Lock()
			err := resetSettings(path, v)
			if err == nil {
				prefs = v
			}
			configErr = err
			mu.Unlock()
			http.Redirect(w, r, "/status", http.StatusSeeOther)
			return
		}
		var v settings
		switch r.PostForm.Get("enabled") {
		case "on":
			v.StartupCheckEnabled = true
		case "off":
		default:
			http.Error(w, "Choose on or off.", http.StatusBadRequest)
			return
		}
		mu.Lock()
		err := saveSettings(path, v)
		if err == nil {
			prefs = v
		}
		configErr = err
		mu.Unlock()
		http.Redirect(w, r, "/status", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /quit", func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1" || r.FormValue("force") == "1"
		if !force && len(hasActive) > 0 && hasActive[0] != nil && hasActive[0]() {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_, _ = fmt.Fprintln(w, "A bout is currently underway. Return to the desk to finish or cancel it, or confirm Quit from the top bar.")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "Shinpanda has closed. You can close this tab.")
		quit()
	})
}

func protectLocal(host string, mux http.Handler) http.Handler {
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "Use the local address printed by Shinpanda.", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		protected.ServeHTTP(w, r)
	})
}

func dataFolder() (string, error) {
	if runtime.GOOS == "linux" {
		if base := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(base) {
			return filepath.Join(base, "shinpanda"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", "shinpanda"), nil
	}
	var base string
	var err error
	if runtime.GOOS == "windows" {
		base, err = os.UserCacheDir()
	} else {
		base, err = os.UserConfigDir()
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "shinpanda", "data"), nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url) // #nosec G204 -- URL comes exclusively from the bound loopback listener.
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url) // #nosec G204 -- URL comes exclusively from the bound loopback listener.
	default:
		cmd = exec.Command("xdg-open", url) // #nosec G204 -- URL comes exclusively from the bound loopback listener.
	}
	if err := cmd.Run(); err != nil {
		log.Printf("Open %s in your browser. Browser launch failed: %v", url, err)
	}
}

func run() error {
	data := flag.String("data-dir", "", "folder for local tournament data")
	config := flag.String("config", "", "path to the local JSON settings file")
	headless := flag.Bool("no-browser", false, "print the local address without opening a browser")
	showVersion := flag.Bool("version", false, "print the Shinpanda version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Printf("shinpanda %s\n", version)
		return nil
	}
	var err error
	if *data == "" {
		*data, err = dataFolder()
		if err != nil {
			return fmt.Errorf("locate data folder: %w", err)
		}
	}
	if *config == "" {
		*config, err = defaultConfigPath()
		if err != nil {
			return err
		}
	}
	*data, err = filepath.Abs(*data)
	if err != nil {
		return fmt.Errorf("locate data folder: %w", err)
	}
	*config, err = filepath.Abs(*config)
	if err != nil {
		return fmt.Errorf("locate settings: %w", err)
	}
	releaseLock := acquireStartupLock(*data)
	if existingURL, ok := tryExistingInstance(*data); ok {
		releaseLock()
		fmt.Println(existingURL)
		if !*headless {
			openBrowser(existingURL)
		}
		return nil
	}
	prefs, configErr := loadSettings(*config)
	// Prefer a stable loopback port so browser preferences (theme, flip, TV settings,
	// timer checkpoints) survive restarts; fall back to an ephemeral port if busy.
	ln, err := net.Listen("tcp4", "127.0.0.1:41905")
	if err != nil {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		releaseLock()
		return fmt.Errorf("open local window: %w", err)
	}
	host := ln.Addr().String()
	ctx, quit := signal.NotifyContext(context.Background(), shutdownSignals()...)
	defer quit()
	s := startCheck(*data, configErr == nil && prefs.StartupCheckEnabled, startupcheck.Check)
	service, err := session.Open(*data)
	if err != nil {
		releaseLock()
		_ = ln.Close()
		waitCheck, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		select {
		case <-s.done:
		case <-waitCheck.Done():
		}
		cancel()
		return fmt.Errorf("open club sessions: %w", err)
	}
	defer func() {
		if err := service.Close(); err != nil {
			log.Printf("close club sessions: %v", err)
		}
	}()
	srv := http.Server{Handler: appHandler(s, host, *config, prefs, configErr, quit, service), ReadHeaderTimeout: 5 * time.Second}
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(ln) }()
	url := "http://" + host + "/"
	if err := writeInstanceFile(*data, url); err != nil {
		log.Printf("record active instance: %v", err)
	}
	releaseLock()
	defer removeInstanceFile(*data)
	fmt.Println(url)
	if !*headless {
		go openBrowser(url)
	}
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
	}
	end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(end); err != nil {
		return fmt.Errorf("close local window: %w", err)
	}
	// Allow an in-flight rehearsal to close SQLite and remove its scratch folder.
	select {
	case <-s.done:
	case <-end.Done():
	}
	if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
