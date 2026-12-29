package store

import (
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// Quarantine resource bounds protect laptops from forged-identity flooding.
const (
	MaxQuarantinePerDeviceEvents = 256
	MaxQuarantinePerDeviceBytes  = 1 << 20 // 1 MiB
	MaxQuarantineGlobalEvents    = 4096
	MaxQuarantineGlobalBytes     = 16 << 20 // 16 MiB
	MaxImportedEventBytes        = 256 << 10
)

// ForkRecord records a conflicting event encountered for an already-persisted
// (device, seq) or a per-device prefix digest mismatch detected during sync.
type ForkRecord struct {
	Device     core.DeviceID `json:"device"`
	Seq        uint64        `json:"seq"`
	Reason     string        `json:"reason"`
	Event      core.Event    `json:"event,omitzero"`
	DetectedAt int64         `json:"detected_at"`
}

// ImportReport summarizes an atomic Store.ImportVerified transaction.
type ImportReport struct {
	Inserted           int             `json:"inserted"`
	Duplicates         int             `json:"duplicates"`
	Quarantined        int             `json:"quarantined"`
	QuarantineOverflow int             `json:"quarantine_overflow"`
	Rejected           int             `json:"rejected"`
	Released           int             `json:"released"`
	EnrolledDevices    []core.DeviceID `json:"enrolled_devices,omitempty"`
	Forks              []ForkRecord    `json:"forks,omitempty"`
	NewResults         int             `json:"new_results"`
}

func isImportResultEvent(t core.EventType) bool {
	switch t {
	case core.MatchEnded, core.HanteiDecided, core.Fusen, core.Kiken,
		core.ResultCorrected, core.ResultVoided, core.ResultAdopted:
		return true
	default:
		return false
	}
}

// ImportVerified atomically verifies, quarantines, resolves replay-authorized
// enrollments to a fixed point, releases newly verified quarantined events,
// and records any ID conflicts as forks without rolling back valid events.
// Trust is anchored strictly in persisted bootstrap/trust state—never in
// untrusted keys supplied by the caller.
func (s *Store) ImportVerified(events []core.Event) (ImportReport, error) {
	var report ImportReport
	if len(events) == 0 {
		return report, nil
	}
	s.reducerMu.Lock()
	defer s.reducerMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return report, fmt.Errorf("begin verified import: %w", err)
	}
	defer rollback(tx)

	bootstrap, keys, err := publicTrust(tx)
	if err != nil {
		return report, err
	}
	if bootstrap == "" || len(keys[bootstrap]) != ed25519.PublicKeySize {
		return report, errors.New("bootstrap trust must be established before importing events")
	}

	nowMs := time.Now().UnixMilli()
	// Load all isolated forked devices fail-closed: lookup errors abort import
	// rather than admitting potentially divergent branch events.
	forkedDevices := map[core.DeviceID]bool{}
	frows, err := tx.Query("SELECT device FROM forked_devices UNION SELECT DISTINCT device FROM forks")
	if err != nil {
		return report, fmt.Errorf("read forked device isolation state: %w", err)
	}
	for frows.Next() {
		var fd core.DeviceID
		if err := frows.Scan(&fd); err != nil {
			_ = frows.Close()
			return report, fmt.Errorf("scan forked device: %w", err)
		}
		if fd != "" {
			forkedDevices[fd] = true
		}
	}
	if err := frows.Err(); err != nil {
		_ = frows.Close()
		return report, fmt.Errorf("iterate forked devices: %w", err)
	}
	_ = frows.Close()

	insertVerified := func(e core.Event, fromQuarantine bool) error {
		if !e.ID.Valid() || !e.HLC.ValidForImport() {
			report.Rejected++
			return nil
		}
		pub := keys[e.ID.Device]
		if len(pub) != ed25519.PublicKeySize || core.Verify(e, pub) != nil {
			report.Rejected++
			return nil
		}
		if forkedDevices[e.ID.Device] {
			report.Rejected++
			return nil
		}
		added, err := appendEvent(tx, e)
		if errors.Is(err, core.ErrIDConflict) {
			forkedDevices[e.ID.Device] = true
			rec := ForkRecord{
				Device:     e.ID.Device,
				Seq:        e.ID.Seq,
				Reason:     "conflicting signed event for existing sequence number",
				Event:      e,
				DetectedAt: nowMs,
			}
			if rerr := recordForkTx(tx, rec); rerr != nil {
				return rerr
			}
			report.Forks = append(report.Forks, rec)
			return nil
		}
		if err != nil {
			return fmt.Errorf("insert verified event %s: %w", e.ID, err)
		}
		if added {
			report.Inserted++
			if fromQuarantine {
				report.Released++
			}
			if isImportResultEvent(e.Type) {
				report.NewResults++
			}
		} else {
			report.Duplicates++
		}
		return nil
	}

	// Step 1: Process incoming batch—verified known-device events go directly
	// into events; unknown-device events go into content-addressed quarantine.
	for _, e := range events {
		if !e.ID.Valid() || !e.HLC.ValidForImport() {
			report.Rejected++
			continue
		}
		if len(e.Payload) > MaxImportedEventBytes {
			report.Rejected++
			continue
		}
		if _, known := keys[e.ID.Device]; known {
			if err := insertVerified(e, false); err != nil {
				return report, err
			}
			continue
		}
		status, err := insertQuarantineTx(tx, e)
		if err != nil {
			return report, err
		}
		switch status {
		case quarantineInserted:
			report.Quarantined++
		case quarantineDuplicate:
			report.Duplicates++
		case quarantineOverflow:
			report.QuarantineOverflow++
		}
	}

	// Step 2: Fixed-point canonical replay to discover replay-authorized
	// DeviceEnrolled and DeviceInviteClaimed bindings, releasing matching
	// quarantined events atomically inside this transaction.
	const maxEnrollmentPasses = 32
	for range maxEnrollmentPasses {
		accepted, err := eventsFrom(tx)
		if err != nil {
			return report, err
		}
		log, _ := rebuildLog(accepted, keys)
		discovered := core.DiscoverEnrolledKeys(log, bootstrap)

		quarantined, err := quarantinedEventsTx(tx)
		if err != nil {
			return report, err
		}
		if len(quarantined) > 0 {
			for dev, pub := range core.DiscoverInviteClaimCandidates(log, bootstrap, quarantined) {
				if _, exists := discovered[dev]; !exists {
					discovered[dev] = pub
				}
			}
		}

		newDevices := make([]core.DeviceID, 0)
		for _, dev := range slices.Sorted(maps.Keys(discovered)) {
			pub := discovered[dev]
			if existing, ok := keys[dev]; ok {
				if !bytes.Equal(existing, pub) {
					rec := ForkRecord{
						Device:     dev,
						Reason:     "conflicting public key discovered during enrollment replay",
						DetectedAt: nowMs,
					}
					if rerr := recordForkTx(tx, rec); rerr != nil {
						return report, rerr
					}
					report.Forks = append(report.Forks, rec)
				}
				continue
			}
			if err := enroll(tx, dev, pub); err != nil {
				return report, err
			}
			keys[dev] = slices.Clone(pub)
			newDevices = append(newDevices, dev)
			report.EnrolledDevices = append(report.EnrolledDevices, dev)
		}
		if len(newDevices) == 0 {
			break
		}

		// Promote verified quarantined rows for newly enrolled devices and
		// discard forged ones so they never linger or block valid events.
		for _, dev := range newDevices {
			qRows, err := quarantinedForDeviceTx(tx, dev)
			if err != nil {
				return report, err
			}
			for _, qr := range qRows {
				if _, err := tx.Exec("DELETE FROM quarantine WHERE content_sha256=?", qr.digest); err != nil {
					return report, fmt.Errorf("delete promoted quarantine row: %w", err)
				}
				if err := insertVerified(qr.event, true); err != nil {
					return report, err
				}
			}
		}
	}

	if err := commit(tx); err != nil {
		return report, err
	}
	// Invalidate cached reducer so subsequent reads/writes replay canonical state.
	s.reducer = nil
	return report, nil
}

type quarantineStatus int

const (
	quarantineInserted quarantineStatus = iota
	quarantineDuplicate
	quarantineOverflow
)

func insertQuarantineTx(tx *sql.Tx, e core.Event) (quarantineStatus, error) {
	raw, err := json.Marshal(e)
	if err != nil {
		return 0, fmt.Errorf("encode quarantined event: %w", err)
	}
	if len(raw) > MaxImportedEventBytes+4096 {
		return quarantineOverflow, nil
	}
	digest := core.ContentDigest(e)
	var exists int
	if err := tx.QueryRow("SELECT COUNT(1) FROM quarantine WHERE content_sha256=?", digest[:]).Scan(&exists); err != nil {
		return 0, fmt.Errorf("check quarantine duplicate: %w", err)
	}
	if exists > 0 {
		return quarantineDuplicate, nil
	}
	var devCount, devBytes, globalCount, globalBytes int
	if err := tx.QueryRow("SELECT COUNT(1), COALESCE(SUM(byte_size),0) FROM quarantine WHERE device=?", e.ID.Device).Scan(&devCount, &devBytes); err != nil {
		return 0, fmt.Errorf("check device quarantine limits: %w", err)
	}
	if devCount >= MaxQuarantinePerDeviceEvents || devBytes+len(raw) > MaxQuarantinePerDeviceBytes {
		return quarantineOverflow, nil
	}
	if err := tx.QueryRow("SELECT COUNT(1), COALESCE(SUM(byte_size),0) FROM quarantine").Scan(&globalCount, &globalBytes); err != nil {
		return 0, fmt.Errorf("check global quarantine limits: %w", err)
	}
	if globalCount >= MaxQuarantineGlobalEvents || globalBytes+len(raw) > MaxQuarantineGlobalBytes {
		return quarantineOverflow, nil
	}
	if _, err := tx.Exec(
		"INSERT INTO quarantine(content_sha256,device,seq,hlc_wall,hlc_logical,event_json,byte_size) VALUES(?,?,?,?,?,?,?)",
		digest[:], e.ID.Device, e.ID.Seq, e.HLC.Wall, e.HLC.Logical, raw, len(raw),
	); err != nil {
		return 0, fmt.Errorf("insert quarantine row: %w", err)
	}
	return quarantineInserted, nil
}

type quarantineRow struct {
	digest []byte
	event  core.Event
}

func quarantinedEventsTx(tx *sql.Tx) ([]core.Event, error) {
	rows, err := tx.Query("SELECT event_json FROM quarantine ORDER BY hlc_wall, hlc_logical, device, seq")
	if err != nil {
		return nil, fmt.Errorf("query quarantine: %w", err)
	}
	defer closeRows(rows)
	var out []core.Event
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan quarantine row: %w", err)
		}
		var e core.Event
		if err := json.Unmarshal(raw, &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func quarantinedForDeviceTx(tx *sql.Tx, dev core.DeviceID) ([]quarantineRow, error) {
	rows, err := tx.Query("SELECT content_sha256, event_json FROM quarantine WHERE device=? ORDER BY seq, hlc_wall, hlc_logical", dev)
	if err != nil {
		return nil, fmt.Errorf("query device quarantine: %w", err)
	}
	defer closeRows(rows)
	var out []quarantineRow
	for rows.Next() {
		var digest, raw []byte
		if err := rows.Scan(&digest, &raw); err != nil {
			return nil, fmt.Errorf("scan device quarantine row: %w", err)
		}
		var e core.Event
		if err := json.Unmarshal(raw, &e); err != nil {
			continue
		}
		out = append(out, quarantineRow{digest: digest, event: e})
	}
	return out, rows.Err()
}

func recordForkTx(tx *sql.Tx, rec ForkRecord) error {
	// ALWAYS persist device isolation independently of the diagnostic forks cap!
	if rec.Device != "" {
		if _, err := tx.Exec(
			"INSERT INTO forked_devices(device,first_seq,detected_at) VALUES(?,?,?) ON CONFLICT(device) DO NOTHING",
			rec.Device, rec.Seq, rec.DetectedAt,
		); err != nil {
			return fmt.Errorf("persist forked device isolation: %w", err)
		}
	}
	var exists int
	if err := tx.QueryRow("SELECT COUNT(1) FROM forks WHERE device=? AND seq=? AND reason=?", rec.Device, rec.Seq, rec.Reason).Scan(&exists); err != nil {
		return fmt.Errorf("check duplicate fork record: %w", err)
	}
	if exists > 0 {
		return nil
	}
	var total int
	if err := tx.QueryRow("SELECT COUNT(1) FROM forks").Scan(&total); err != nil {
		return fmt.Errorf("count fork records: %w", err)
	}
	if total >= 512 {
		return nil
	}
	raw, err := json.Marshal(rec.Event)
	if err != nil {
		raw = []byte("{}")
	}
	if _, err := tx.Exec(
		"INSERT INTO forks(device,seq,reason,event_json,detected_at) VALUES(?,?,?,?,?)",
		rec.Device, rec.Seq, rec.Reason, raw, rec.DetectedAt,
	); err != nil {
		return fmt.Errorf("record fork: %w", err)
	}
	return nil
}

// QuarantinedEvents returns all currently quarantined unverified events.
func (s *Store) QuarantinedEvents() ([]core.Event, error) {
	tx, err := s.beginRead()
	if err != nil {
		return nil, fmt.Errorf("begin quarantine read: %w", err)
	}
	defer rollback(tx)
	return quarantinedEventsTx(tx)
}

// RecordFork persists a detected log fork (for example, a prefix-digest
// mismatch discovered during sync exchange).
func (s *Store) RecordFork(rec ForkRecord) error {
	if rec.DetectedAt == 0 {
		rec.DetectedAt = time.Now().UnixMilli()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin fork record: %w", err)
	}
	defer rollback(tx)
	if err := recordForkTx(tx, rec); err != nil {
		return err
	}
	return commit(tx)
}

// IsDeviceForked reports whether dev is currently isolated in forked_devices.
func (s *Store) IsDeviceForked(dev core.DeviceID) (bool, error) {
	if dev == "" {
		return false, nil
	}
	var found int
	err := s.db.QueryRow("SELECT 1 FROM forked_devices WHERE device=? LIMIT 1", string(dev)).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("query forked device %s: %w", dev, err)
	}
	return true, nil
}

// ForkedDevices returns every device currently isolated in the uncapped
// forked_devices table.
func (s *Store) ForkedDevices() ([]core.DeviceID, error) {
	rows, err := s.db.Query("SELECT device FROM forked_devices")
	if err != nil {
		return nil, fmt.Errorf("query forked devices: %w", err)
	}
	defer closeRows(rows)
	var out []core.DeviceID
	for rows.Next() {
		var dev string
		if err := rows.Scan(&dev); err != nil {
			return nil, fmt.Errorf("scan forked device: %w", err)
		}
		out = append(out, core.DeviceID(dev))
	}
	return out, rows.Err()
}

// Forks returns all persisted fork records in detection order.
func (s *Store) Forks() ([]ForkRecord, error) {
	rows, err := s.db.Query("SELECT device, seq, reason, event_json, detected_at FROM forks ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("query forks: %w", err)
	}
	defer closeRows(rows)
	var out []ForkRecord
	for rows.Next() {
		var rec ForkRecord
		var raw []byte
		if err := rows.Scan(&rec.Device, &rec.Seq, &rec.Reason, &raw, &rec.DetectedAt); err != nil {
			return nil, fmt.Errorf("scan fork row: %w", err)
		}
		_ = json.Unmarshal(raw, &rec.Event)
		out = append(out, rec)
	}
	return out, rows.Err()
}
