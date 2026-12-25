package core

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
)

// TableAuthority describes who may act for the main table at this point in replay.
type TableAuthority struct {
	Main                   DeviceID
	Backup                 DeviceID
	Revision               EventID
	Tenure                 EventID
	BackupDesignationEvent EventID
	ValidDesignations      map[EventID]DeviceID
}

func (a TableAuthority) clone() TableAuthority {
	a.ValidDesignations = maps.Clone(a.ValidDesignations)
	return a
}

// BackupDesignation selects the only standby allowed to take over while the main
// table is offline. An empty Backup revokes the current designation.
type BackupDesignation struct {
	Previous     EventID  `json:"previous"`
	Backup       DeviceID `json:"backup,omitempty"`
	ForceReplace bool     `json:"force_replace,omitempty"`
}

// MainHandoff moves authority to a new writer generation. A live main can
// directly author it. A standby may take over with its own active writer or
// issue a detached authorization for a fresh writer on a recovered database.
type MainHandoff struct {
	Previous     EventID  `json:"previous"`
	Successor    DeviceID `json:"successor"`
	AuthorizedBy DeviceID `json:"authorized_by,omitempty"`
	Proof        []byte   `json:"proof,omitempty"`
	Designation  EventID  `json:"designation,omitempty"`
	ThroughSeq   uint64   `json:"through_seq,omitempty"`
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
	if h.Designation.Valid() || h.ThroughSeq > 0 {
		body, _ := json.Marshal([7]string{
			string(logID),
			h.Previous.String(),
			string(h.Successor),
			string(h.AuthorizedBy),
			fmt.Sprintf("%x", key),
			h.Designation.String(),
			fmt.Sprintf("%d", h.ThroughSeq),
		})
		return append([]byte("shinpanda-main-handoff-v2\n"), body...)
	}
	body, _ := json.Marshal([5]string{string(logID), h.Previous.String(), string(h.Successor), string(h.AuthorizedBy), fmt.Sprintf("%x", key)})
	return append([]byte("shinpanda-main-handoff-v1\n"), body...)
}

func (a *TableAuthority) change(logID EntityID, e Event, keys KeyRing) error {
	return a.changeChecked(logID, e, keys, nil)
}

func (a *TableAuthority) changeChecked(logID EntityID, e Event, keys KeyRing, s *TournamentState) error {
	isRevoked := func(dev DeviceID, seq uint64) bool {
		if s == nil {
			return false
		}
		return s.deviceRevoked(dev, seq)
	}
	isMainCutOff := func(dev DeviceID, seq uint64) bool {
		if s == nil {
			return false
		}
		return s.mainCutOff(dev, seq)
	}
	if isRevoked(e.ID.Device, e.ID.Seq) {
		if s != nil {
			s.recordInbox(e, "", "", "Revoked station attempted authority change")
		}
		return errors.New("revoked station cannot change table authority")
	}

	if e.Type == BackupMainDesignated {
		p, err := decode[BackupDesignation](e)
		if err != nil {
			return err
		}
		if e.ID.Device != a.Main {
			return errors.New("standby designation requires the current main and authority revision")
		}
		if isMainCutOff(e.ID.Device, e.ID.Seq) {
			reason := "Main authority moved; standby designation exceeded handoff cutoff"
			if s != nil {
				s.recordInbox(e, "", "", reason)
			}
			return errors.New(reason)
		}
		if p.Previous != a.Revision || p.Backup == a.Main {
			return errors.New("standby designation requires the current main and authority revision")
		}
		if p.Backup != "" && isRevoked(p.Backup, 0) {
			return errors.New("cannot designate a revoked station as standby")
		}
		if p.Backup != "" && s != nil && s.Tournament.ProtocolVersion >= 2 && !s.isEnrolledActive(p.Backup) {
			return errors.New("standby must be an active enrolled station")
		}
		a.Backup = p.Backup
		a.Revision = e.ID
		if p.Backup == "" || p.ForceReplace {
			a.ValidDesignations = map[EventID]DeviceID{}
		}
		if p.Backup != "" {
			a.BackupDesignationEvent = e.ID
			if a.ValidDesignations == nil {
				a.ValidDesignations = map[EventID]DeviceID{}
			}
			a.ValidDesignations[e.ID] = p.Backup
		} else {
			a.BackupDesignationEvent = EventID{}
		}
		return nil
	}

	p, err := decode[MainHandoff](e)
	if err != nil {
		return err
	}
	if p.Successor == "" || p.Successor == a.Main {
		return errors.New("invalid successor or stale authority revision")
	}
	if isRevoked(p.Successor, 0) {
		if s != nil {
			s.recordInbox(e, "", "", "Cannot promote a revoked station to Main")
		}
		return errors.New("cannot transfer authority to a revoked station")
	}
	if p.AuthorizedBy != "" && isRevoked(p.AuthorizedBy, 0) {
		if s != nil {
			s.recordInbox(e, "", "", "Revoked station cannot authorize recovery handoff")
		}
		return errors.New("revoked station cannot authorize main-table recovery")
	}
	if e.ID.Device == a.Main && isMainCutOff(e.ID.Device, e.ID.Seq) {
		reason := "Competing Main handoff exceeded authority cutoff"
		if s != nil {
			s.recordInbox(e, "", "", reason)
		}
		return errors.New(reason)
	}

	oldMain := a.Main
	switch {
	case p.AuthorizedBy != "" || len(p.Proof) > 0:
		// Detached recovery proof: validate issuer is current Main or designated Standby (and not revoked).
		validIssuer := p.AuthorizedBy == a.Main || p.AuthorizedBy == a.Backup
		if !validIssuer && p.Designation.Valid() && a.ValidDesignations[p.Designation] == p.AuthorizedBy {
			validIssuer = true
		}
		if !validIssuer {
			if s != nil {
				s.recordInbox(e, "", "", "Recovery authorization issuer is not current Main or Standby")
			}
			return errors.New("invalid main-table recovery authorization")
		}
		if p.Previous != a.Revision && (!p.Designation.Valid() || a.ValidDesignations[p.Designation] != p.AuthorizedBy) {
			if s != nil {
				s.recordInbox(e, "", "", "Competing or stale Main recovery handoff")
			}
			return errors.New("invalid successor or stale authority revision")
		}
		issuer := keys[p.AuthorizedBy]
		successor := keys[p.Successor]
		if e.ID.Device != p.Successor || p.AuthorizedBy == "" ||
			len(issuer) != ed25519.PublicKeySize || len(successor) != ed25519.PublicKeySize ||
			!ed25519.Verify(issuer, p.message(logID, successor), p.Proof) {
			return errors.New("invalid main-table recovery authorization")
		}
	case e.ID.Device == a.Main:
		if p.Previous != a.Revision {
			if s != nil {
				s.recordInbox(e, "", "", "Competing or stale Main handoff")
			}
			return errors.New("invalid successor or stale authority revision")
		}
	case p.Designation.Valid() && a.ValidDesignations[p.Designation] == e.ID.Device && p.Successor == e.ID.Device:
		// Standby promotion citing its valid BackupMainDesignated event succeeds
		// even if partitioned old Main advanced Revision with a later event.
	case a.Backup != "" && e.ID.Device == a.Backup && p.Successor == a.Backup:
		if p.Previous != a.Revision {
			if s != nil {
				s.recordInbox(e, "", "", "Competing or stale Standby promotion")
			}
			return errors.New("invalid successor or stale authority revision")
		}
	default:
		if s != nil {
			s.recordInbox(e, "", "", "Competing or unauthorized Main promotion/handoff")
		}
		return errors.New("main-table handoff requires the main or its designated standby")
	}

	oldTenure := a.Tenure
	if s != nil {
		// When active Main directly authors MainChanged, the handoff event
		// itself (e.ID.Seq) is the final authorized Main event of oldTenure so
		// Pass 2 never invalidates the handoff it just discovered. When Standby
		// promotes (e.ID.Device != oldMain), p.ThroughSeq strictly cuts off oldMain.
		cutoffSeq := p.ThroughSeq
		if e.ID.Device == oldMain && e.ID.Seq > cutoffSeq {
			cutoffSeq = e.ID.Seq
		}
		s.cutoffs.setMainCutoff(oldTenure, oldMain, cutoffSeq, s.Tournament.ProtocolVersion >= 2)
		if s.emittedCutoffs != nil {
			s.emittedCutoffs.setMainCutoff(oldTenure, oldMain, cutoffSeq, s.Tournament.ProtocolVersion >= 2)
		}
	}
	*a = TableAuthority{Main: p.Successor, Revision: e.ID, Tenure: e.ID}
	if s != nil && s.Devices != nil {
		if dev, ok := s.Devices[p.Successor]; ok && !dev.Revoked {
			dev.Role = RoleMain
			dev.Revision = e.ID
			s.Devices[p.Successor] = dev
		}
	}
	return nil
}

// CourtReassignment rebinds an existing court to its replacement writer.
type CourtReassignment struct {
	CourtID            EntityID `json:"court_id"`
	Previous           DeviceID `json:"previous"`
	Device             DeviceID `json:"device"`
	ExpectedAssignment EventID  `json:"expected_assignment,omitempty"`
	ThroughSeq         uint64   `json:"through_seq,omitempty"`
}
