package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// version is stamped at build time via -ldflags "-X main.version=v0.2.0-preview".
var version = "dev"

const instanceFileName = "instance.json"

type instanceInfo struct {
	URL     string `json:"url"`
	PID     int    `json:"pid"`
	DataDir string `json:"dataDir"`
}

type pingResponse struct {
	App     string `json:"app"`
	Version string `json:"version"`
	DataDir string `json:"dataDir"`
}

func instanceFilePath(dataDir string) string {
	return filepath.Join(dataDir, instanceFileName)
}

func canonicalDataDir(dir string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	} else if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	return dir
}

// parseLoopbackInstanceURL strictly validates and reconstructs a canonical loopback URL
// (http://127.0.0.1:<port>/) so tampered instance.json files cannot redirect browser launches
// or outbound pings off loopback.
func parseLoopbackInstanceURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	if u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	if u.Path != "" && u.Path != "/" {
		return "", false
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil || host != "127.0.0.1" {
		return "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", false
	}
	return "http://127.0.0.1:" + strconv.Itoa(port) + "/", true
}

func readInstanceFile(dataDir string) (instanceInfo, bool) {
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return instanceInfo{}, false
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(instanceFileName)
	if err != nil {
		return instanceInfo{}, false
	}
	var info instanceInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return instanceInfo{}, false
	}
	return info, true
}

// tryExistingInstance checks whether another Shinpanda process is already serving
// the same data directory on loopback. If verified via /api/ping, it returns the
// canonical running URL so this launch can open/focus the existing window and exit cleanly.
func tryExistingInstance(dataDir string) (string, bool) {
	client := &http.Client{
		Timeout: 500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return tryExistingInstanceWithClient(dataDir, client)
}

func tryExistingInstanceWithClient(dataDir string, client *http.Client) (string, bool) {
	info, ok := readInstanceFile(dataDir)
	if !ok {
		return "", false
	}
	canonicalURL, ok := parseLoopbackInstanceURL(info.URL)
	if !ok {
		return "", false
	}
	pingURL := canonicalURL + "api/ping"
	resp, err := client.Get(pingURL) // #nosec G107 -- URL strictly parsed and pinned to 127.0.0.1 loopback.
	if err != nil {
		return "", false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var ping pingResponse
	if err := json.NewDecoder(resp.Body).Decode(&ping); err != nil {
		return "", false
	}
	if ping.App != "shinpanda" || canonicalDataDir(ping.DataDir) != canonicalDataDir(dataDir) {
		return "", false
	}
	return canonicalURL, true
}

func writeInstanceFile(dataDir, rawURL string) error {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(instanceInfo{
		URL:     rawURL,
		PID:     os.Getpid(),
		DataDir: canonicalDataDir(dataDir),
	})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dataDir, "instance-*.tmp")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, instanceFilePath(dataDir)); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func removeInstanceFile(dataDir string) {
	info, ok := readInstanceFile(dataDir)
	if !ok || info.PID != os.Getpid() {
		return
	}
	_ = os.Remove(instanceFilePath(dataDir))
}

// acquireStartupLock briefly serializes simultaneous double-click launches against
// the same dataDir so only one process binds and writes instance.json.
func acquireStartupLock(dataDir string) func() {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return func() {}
	}
	lockPath := filepath.Join(dataDir, "startup.lock")
	deadline := time.Now().Add(2 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600) // #nosec G304 -- path derived from dataDir.
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }
		}
		if fi, statErr := os.Stat(lockPath); statErr == nil && time.Since(fi.ModTime()) > 10*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return func() {}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// removableMediaWarning returns a calm advisory if Shinpanda or its data folder
// appears to be running directly from a removable USB drive.
func removableMediaWarning(dataDir string) string {
	paths := []string{dataDir}
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, exe)
	}
	for _, p := range paths {
		clean := filepath.Clean(p)
		switch runtime.GOOS {
		case "darwin":
			if strings.HasPrefix(clean, "/Volumes/") {
				return "Shinpanda appears to be running from an external volume (" + clean + "). Copy the app and data folder to the laptop's local drive before scoring so an unplugged USB stick cannot interrupt a bout."
			}
		case "linux":
			if strings.HasPrefix(clean, "/media/") || strings.HasPrefix(clean, "/run/media/") {
				return "Shinpanda appears to be running from removable media (" + clean + "). Copy the app and data folder to the laptop's local drive before scoring so an unplugged USB stick cannot interrupt a bout."
			}
		}
	}
	return ""
}
