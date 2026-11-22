package core

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
)

// TableAuthority describes who may act for the main table at this point in replay.
type TableAuthority struct {
	Main     DeviceID
	Backup   DeviceID
	Revision EventID
}

// BackupDesignation selects the only standby allowed to take over while the main
// table is offline. An empty Backup revokes the current designation.
type BackupDesignation struct {
	Previous EventID  `json:"previous"`
	Backup   DeviceID `json:"backup,omitempty"`
}

// MainHandoff moves authority to a new writer generation. A live main can
// directly author it. A standby may take over with its own active writer or
// issue a detached authorization for a fresh writer on a recovered database.
type MainHandoff struct {
	Previous     EventID  `json:"previous"`
	Successor    DeviceID `json:"successor"`
	AuthorizedBy DeviceID `json:"authorized_by,omitempty"`
	Proof        []byte   `json:"proof,omitempty"`
}

// Authorize binds a fresh writer's identity and public key to this log and
// authority revision without consuming a sequence on the unavailable database.
func (h *MainHandoff) Authorize(logID EntityID, successor ed25519.PublicKey, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize || len(successor) != ed25519.PublicKeySize || !logID.Valid() || !h.Previous.Valid() ||
		h.Successor == "" || h.AuthorizedBy == "" {
		return errors.New("invalid recovery authorization")
	}
	h.Proof = ed25519.Sign(key, h.message(logID, successor))
	return nil
}

func (h MainHandoff) message(logID EntityID, key ed25519.PublicKey) []byte {
	// A fixed string tuple, scoped separately from ordinary signed events.
	body, _ := json.Marshal([5]string{string(logID), h.Previous.String(), string(h.Successor), string(h.AuthorizedBy), fmt.Sprintf("%x", key)})
	return append([]byte("shinpanda-main-handoff-v1\n"), body...)
}

func (a *TableAuthority) change(logID EntityID, e Event, keys KeyRing) error {
	if e.Type == BackupMainDesignated {
		p, err := decode[BackupDesignation](e)
		if err != nil {
			return err
		}
		if e.ID.Device != a.Main || p.Previous != a.Revision || p.Backup == a.Main {
			return errors.New("standby designation requires the current main and authority revision")
		}
		a.Backup = p.Backup
		a.Revision = e.ID
		return nil
	}
	p, err := decode[MainHandoff](e)
	if err != nil {
		return err
	}
	if p.Previous != a.Revision || p.Successor == "" || p.Successor == a.Main {
		return errors.New("invalid successor or stale authority revision")
	}
	switch {
	case p.AuthorizedBy != "" || len(p.Proof) > 0:
		issuer := keys[p.AuthorizedBy]
		successor := keys[p.Successor]
		if e.ID.Device != p.Successor || p.AuthorizedBy == "" || (p.AuthorizedBy != a.Main && p.AuthorizedBy != a.Backup) ||
			len(issuer) != ed25519.PublicKeySize || len(successor) != ed25519.PublicKeySize ||
			!ed25519.Verify(issuer, p.message(logID, successor), p.Proof) {
			return errors.New("invalid main-table recovery authorization")
		}
	case e.ID.Device == a.Main:
	case a.Backup != "" && e.ID.Device == a.Backup && p.Successor == a.Backup:
	default:
		return errors.New("main-table handoff requires the main or its designated standby")
	}
	*a = TableAuthority{Main: p.Successor, Revision: e.ID}
	return nil
}

// CourtReassignment rebinds an existing court to its replacement writer.
type CourtReassignment struct {
	CourtID  EntityID `json:"court_id"`
	Previous DeviceID `json:"previous"`
	Device   DeviceID `json:"device"`
}
