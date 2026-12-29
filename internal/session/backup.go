package session

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// BackupInfo describes one verified local SQLite backup copy in <dataDir>/backups/.
type BackupInfo struct {
	Filename    string `json:"filename"`
	SessionID   string `json:"sessionID,omitempty"`
	SessionName string `json:"sessionName,omitempty"`
	CreatedAt   string `json:"createdAt"`
	SizeBytes   int64  `json:"sizeBytes"`
	Auto        bool   `json:"auto,omitempty"`
	PreRestore  bool   `json:"preRestore,omitempty"`
	Practice    bool   `json:"practice,omitempty"`
}

func (s *Service) backupDir() string {
	return filepath.Join(s.dir, "backups")
}

func safeBackupSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
		if b.Len() >= 28 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "session"
	}
	return out
}

// BackupSession writes a verified point-in-time SQLite snapshot of session id
// into <dataDir>/backups/ using store.Backup.
func (s *Service) BackupSession(id string) (BackupInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return BackupInfo{}, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		return BackupInfo{}, err
	}
	l, err := s.openLocked(rtx, id, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		return BackupInfo{}, err
	}
	st, err := l.state()
	if err != nil {
		return BackupInfo{}, err
	}
	dir := s.backupDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return BackupInfo{}, err
	}
	now := time.Now().UTC()
	// Include milliseconds so rapid double-clicks never collide.
	base := fmt.Sprintf("%s-%s", safeBackupSlug(st.Tournament.Name), now.Format("20060102-150405.000"))
	filename := base + ".sqlite"
	dest := filepath.Join(dir, filename)
	if _, err := os.Lstat(dest); err == nil {
		filename = fmt.Sprintf("%s-%d.sqlite", base, now.UnixNano()%100000)
		dest = filepath.Join(dir, filename)
	}
	if err := l.db.Backup(dest); err != nil {
		return BackupInfo{}, err
	}
	info, err := os.Stat(dest)
	if err != nil {
		return BackupInfo{}, err
	}
	return BackupInfo{
		Filename:    filename,
		SessionID:   l.id,
		SessionName: st.Tournament.Name,
		CreatedAt:   now.Format(time.RFC3339),
		SizeBytes:   info.Size(),
	}, nil
}

// autoBackupBestEffort writes a rolling automatic snapshot after every confirmed
// result by backing up to a unique temporary file and atomically renaming it
// over auto-<id>.sqlite so subsequent results always update the recovery copy.
func (s *Service) autoBackupBestEffort(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	l := s.logs[id]
	if l == nil {
		return
	}
	var practiceInt int
	if err := s.catalog.QueryRow("SELECT practice FROM sessions WHERE id=?", id).Scan(&practiceInt); err == nil && practiceInt != 0 {
		return
	}
	dir := s.backupDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	tmpDest := filepath.Join(dir, fmt.Sprintf(".auto-%s-%d.sqlite", id, time.Now().UnixNano()))
	finalDest := filepath.Join(dir, "auto-"+id+".sqlite")
	if err := l.db.Backup(tmpDest); err != nil {
		_ = os.Remove(tmpDest)
		return
	}
	if err := os.Rename(tmpDest, finalDest); err != nil {
		_ = os.Remove(tmpDest)
	}
}

// ListBackups returns all verified SQLite backups in <dataDir>/backups/, newest first.
// File inspection runs outside s.mu so listing backups never blocks live scoring.
func (s *Service) ListBackups() ([]BackupInfo, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("session service is closed")
	}
	dir := s.backupDir()
	practiceIDs := map[string]bool{}
	if rows, err := s.catalog.Query("SELECT id FROM sessions WHERE practice=1"); err == nil {
		for rows.Next() {
			var pid string
			if rows.Scan(&pid) == nil {
				practiceIDs[pid] = true
			}
		}
		_ = rows.Close()
	}
	s.mu.Unlock()

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupInfo{}, nil
		}
		return nil, err
	}
	var out []BackupInfo
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".sqlite") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		item := BackupInfo{
			Filename:   name,
			CreatedAt:  info.ModTime().UTC().Format(time.RFC3339),
			SizeBytes:  info.Size(),
			Auto:       strings.HasPrefix(name, "auto-"),
			PreRestore: strings.HasPrefix(name, "pre-restore-"),
		}
		if db, err := store.OpenExisting(filepath.Join(dir, name)); err == nil {
			if st, err := db.CurrentTournament(); err == nil {
				item.SessionID = string(st.Tournament.ID)
				item.SessionName = st.Tournament.Name
				if practiceIDs[item.SessionID] || strings.HasPrefix(item.SessionName, "Practice Mode") {
					item.Practice = true
				}
			}
			_ = db.Close()
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out, nil
}

// ReadBackup returns the bytes and sanitized filename of a verified backup in <dataDir>/backups/.
func (s *Service) ReadBackup(filename string) ([]byte, string, error) {
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "" || filename == "." || filename == ".." || strings.HasPrefix(filename, ".") || !strings.HasSuffix(filename, ".sqlite") {
		return nil, "", validationError("choose a valid backup file")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, "", errors.New("session service is closed")
	}
	dir := s.backupDir()
	s.mu.Unlock()

	src := filepath.Join(dir, filename)
	fi, err := os.Lstat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", notFoundError("backup file not found", err)
		}
		return nil, "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, "", validationError("choose a valid backup file")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, "", err
	}
	return data, filename, nil
}

// RestoreBackup verifies the chosen backup file, saves a mandatory safety backup
// of any existing live session file, replaces it atomically, and resumes the
// catalog's matching trusted writer key so scoring can continue safely.
func (s *Service) RestoreBackup(filename string) (Summary, error) {
	filename = filepath.Base(strings.TrimSpace(filename))
	if filename == "" || filename == "." || filename == ".." || strings.HasPrefix(filename, ".") || !strings.HasSuffix(filename, ".sqlite") {
		return Summary{}, validationError("choose a valid backup file")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Summary{}, errors.New("session service is closed")
	}
	src := filepath.Join(s.backupDir(), filename)
	fi, err := os.Lstat(src)
	if err != nil {
		return Summary{}, notFoundError("backup file not found", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return Summary{}, validationError("choose a valid backup file")
	}
	// Verify the backup opens and replays cleanly before touching any live session file.
	checkDB, err := store.OpenExisting(src)
	if err != nil {
		return Summary{}, validationError("backup file could not be verified")
	}
	st, err := checkDB.CurrentTournament()
	_ = checkDB.Close()
	if err != nil || !st.Tournament.ID.Valid() {
		return Summary{}, validationError("backup file does not contain a valid tournament")
	}
	sessionID := string(st.Tournament.ID)

	// Look up this laptop's existing trusted writer identity in the catalog.
	var seed []byte
	var deviceStr string
	if err := s.catalog.QueryRow("SELECT seed, device FROM sessions WHERE id=?", sessionID).Scan(&seed, &deviceStr); err != nil {
		return Summary{}, conflictError("this backup came from another laptop and cannot be scored here")
	}
	if len(seed) != ed25519.SeedSize {
		return Summary{}, errors.New("invalid local writer seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	pub := key.Public().(ed25519.PublicKey)
	dev := core.DeviceID(deviceStr)
	if dev == "" {
		dev = core.DeviceID(sessionID)
	}

	dest := filepath.Join(s.dir, sessionID+".sqlite")

	// Always save a safety backup of the existing live file on disk before replacing it
	// (even if the session wasn't already open in memory after an app restart).
	if err := os.MkdirAll(s.backupDir(), 0700); err != nil {
		return Summary{}, err
	}
	// Detach active hub/client/LoRa under lock in a loop so any concurrently
	// started transport is also drained before replacing SQLite.
	for {
		hub, hasHub := s.hubs[sessionID]
		if hasHub {
			delete(s.hubs, sessionID)
		}
		client, hasClient := s.clients[sessionID]
		if hasClient {
			delete(s.clients, sessionID)
		}
		loraRT, hasLoRa := s.loras[sessionID]
		if hasLoRa {
			delete(s.loras, sessionID)
		}
		if !hasHub && !hasClient && !hasLoRa {
			break
		}
		s.mu.Unlock()
		if hasClient {
			client.Stop()
		}
		var stopErr error
		if hasHub {
			stopErr = hub.Stop()
		}
		if hasLoRa {
			stopErr = errors.Join(stopErr, loraRT.Stop())
		}
		s.mu.Lock()
		if stopErr != nil {
			return Summary{}, fmt.Errorf("could not quiesce sync before restore: %w", stopErr)
		}
		if s.closed {
			return Summary{}, errors.New("session service is closed")
		}
	}
	// Fail closed on replication check: if we cannot read the flag, assume replicated!
	var wasReplicated int
	if err := s.catalog.QueryRow("SELECT COALESCE(replicated, 0) FROM sessions WHERE id=?", sessionID).Scan(&wasReplicated); err != nil {
		wasReplicated = 1
	}

	safetyName := fmt.Sprintf("pre-restore-%s-%s.sqlite", safeBackupSlug(st.Tournament.Name), time.Now().UTC().Format("20060102-150405.000"))
	safetyPath := filepath.Join(s.backupDir(), safetyName)
	if l, ok := s.logs[sessionID]; ok {
		if err := l.db.Backup(safetyPath); err != nil {
			return Summary{}, fmt.Errorf("could not save safety copy before restore: %w", err)
		}
		_ = l.db.Close()
		delete(s.logs, sessionID)
		if idx := slices.Index(s.lru, sessionID); idx >= 0 {
			s.lru = slices.Delete(s.lru, idx, idx+1)
		}
	} else if _, statErr := os.Stat(dest); statErr == nil {
		existingDB, err := store.OpenExisting(dest)
		if err != nil {
			return Summary{}, fmt.Errorf("could not open current session for safety copy: %w", err)
		}
		backupErr := existingDB.Backup(safetyPath)
		_ = existingDB.Close()
		if backupErr != nil {
			return Summary{}, fmt.Errorf("could not save safety copy before restore: %w", backupErr)
		}
	}

	if err := copyFileAtomic(src, dest); err != nil {
		return Summary{}, err
	}
	// Remove any leftover WAL/SHM sidecar files from the replaced database.
	_ = os.Remove(dest + "-wal")
	_ = os.Remove(dest + "-shm")

	// Re-open the restored database. In single-laptop mode we resume the
	// trusted writer if the catalog key matches; in multi-station tournaments
	// (len(st.Devices) > 1), resuming an older backup with the same writer ID
	// would fork (device, seq) against peers, so we activate a fresh derived
	// writer identity and persist it in the catalog so Main can re-authorize it.
	restoredDB, err := store.OpenExisting(dest)
	if err != nil {
		return Summary{}, err
	}
	multiStation := wasReplicated != 0 || len(st.Devices) > 1
	var newSeed []byte
	var newDev core.DeviceID
	if multiStation {
		newSeed = make([]byte, ed25519.SeedSize)
		if _, rerr := rand.Read(newSeed); rerr != nil {
			_ = restoredDB.Close()
			return Summary{}, fmt.Errorf("generate fresh recovery key: %w", rerr)
		}
		newPriv := ed25519.NewKeyFromSeed(newSeed)
		newPub := newPriv.Public().(ed25519.PublicKey)
		newDev = core.DerivedDeviceID(newPub)
		if err := restoredDB.ActivateWriter(newDev, newPub); err != nil {
			_ = restoredDB.Close()
			return Summary{}, conflictError(err.Error())
		}
	} else {
		if err := restoredDB.ResumeTrustedWriter(dev, pub); err != nil {
			_ = restoredDB.Close()
			return Summary{}, conflictError(err.Error())
		}
	}
	_ = restoredDB.Close()

	tx, err := s.catalog.Begin()
	if err != nil {
		return Summary{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if multiStation {
		if _, err := tx.Exec("UPDATE sessions SET seed=?, device=? WHERE id=?", newSeed, string(newDev), sessionID); err != nil {
			return Summary{}, fmt.Errorf("update recovered writer identity: %w", err)
		}
	}
	// Clear cached summary revision so restoring an older revision always updates summaries.
	if _, err := tx.Exec("DELETE FROM summaries WHERE id=?", sessionID); err != nil {
		return Summary{}, err
	}
	l, err := s.openLocked(tx, sessionID, false, CreateOptions{})
	if err != nil {
		return Summary{}, err
	}
	rev, err := l.db.Revision()
	if err != nil {
		return Summary{}, err
	}
	v, err := l.view()
	if err != nil {
		return Summary{}, err
	}
	if err := saveSummary(tx, rev, v.Summary); err != nil {
		return Summary{}, err
	}
	if err := tx.Commit(); err != nil {
		return Summary{}, err
	}
	return v.Summary, nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".restore.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
