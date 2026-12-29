package session

import (
	"crypto/ed25519"
	"fmt"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// LoRaStartOptions configures a 915 MHz Waveshare SX1262 LoRa radio link for a session.
type LoRaStartOptions struct {
	Port     string `json:"port,omitempty"`
	Channel  int    `json:"channel,omitempty"`  // 53..77 -> 903..927 MHz (default 65 = 915 MHz)
	PowerDBm int    `json:"powerDBm,omitempty"` // 10..22 dBm (default 10 dBm indoor)
	NetID    int    `json:"netID,omitempty"`    // 0..255 (default 0)
}

// StartLoRaSync validates the Canadian 915 MHz profile, opens and configures the
// connected Waveshare USB-TO-LoRa-HF (SX1262 Ver1.2) dongle, and starts either
// the Head Table LoRa Hub (if Main) or Court LoRa Link (if Court/Helper).
func (s *Service) StartLoRaSync(sessionID string, opts LoRaStartOptions) (lora.TransportStatus, error) {
	prof := lora.CanadianIndoorProfile()
	if opts.Channel != 0 {
		prof.Channel = opts.Channel
		prof.FreqMHz = lora.WaveshareHFBaseMHz + float64(opts.Channel)
	}
	if opts.PowerDBm != 0 {
		prof.PowerDBm = opts.PowerDBm
	}
	if opts.NetID != 0 {
		prof.NetID = opts.NetID
	}
	if err := prof.Validate(); err != nil {
		return lora.TransportStatus{}, validationError(err.Error())
	}

	portPath := strings.TrimSpace(opts.Port)
	if portPath == "" {
		ports, err := lora.DiscoverPorts()
		if err != nil || len(ports) == 0 {
			return lora.TransportStatus{}, validationError("No USB LoRa radio detected. Plug in a Waveshare SX1262 dongle (with antenna attached) or enter its COM/serial port.")
		}
		if len(ports) > 1 {
			return lora.TransportStatus{}, validationError("Multiple serial ports detected — choose the exact Waveshare LoRa port before starting.")
		}
		portPath = ports[0].Path
	}

	// Stop any existing LoRa transport on this session BEFORE reopening the serial port.
	if err := s.StopLoRaSync(sessionID); err != nil {
		return lora.TransportStatus{}, err
	}

	sp, err := lora.OpenSerial(portPath, 115200)
	if err != nil {
		return lora.TransportStatus{}, validationError(fmt.Sprintf("Could not open LoRa USB port %s: %v", portPath, err))
	}
	dongle, err := lora.ConfigureAndVerifyStatus(sp, prof)
	if err != nil {
		_ = sp.Close()
		return lora.TransportStatus{}, validationError(fmt.Sprintf("LoRa dongle check failed: %v", err))
	}
	st, err := s.StartLoRaSyncWithSerial(sessionID, portPath, sp, dongle)
	if err != nil {
		_ = sp.Close()
		return lora.TransportStatus{}, err
	}
	return st, nil
}

// StartLoRaSyncWithSerial attaches an already-configured SerialPort (real dongle
// or in-memory test pipe) to sessionID as a LoRa Hub (Main) or Court Link.
func (s *Service) StartLoRaSyncWithSerial(sessionID, portPath string, sp lora.SerialPort, dongle lora.DongleStatus) (lora.TransportStatus, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return lora.TransportStatus{}, conflictError("session service is closed")
	}
	if s.removing[sessionID] {
		s.mu.Unlock()
		return lora.TransportStatus{}, conflictError("session is being removed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		s.mu.Unlock()
		return lora.TransportStatus{}, err
	}
	l, err := s.openLocked(rtx, sessionID, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		s.mu.Unlock()
		return lora.TransportStatus{}, err
	}

	bootstrap, _, err := l.db.PublicTrust()
	if err != nil {
		s.mu.Unlock()
		return lora.TransportStatus{}, err
	}
	log, _, err := l.db.RestoreLog(nil)
	if err != nil {
		s.mu.Unlock()
		return lora.TransportStatus{}, err
	}
	st := core.FoldTournament(log, bootstrap)
	myRole := st.Devices[l.device].Role
	if myRole == core.RoleDisplay {
		s.mu.Unlock()
		return lora.TransportStatus{}, conflictError("display stations cannot join private LoRa event sync")
	}
	if st.Devices[l.device].Revoked {
		s.mu.Unlock()
		return lora.TransportStatus{}, conflictError("this station has been revoked from the tournament")
	}
	if selfForked, ferr := l.db.IsDeviceForked(l.device); ferr != nil || selfForked {
		s.mu.Unlock()
		return lora.TransportStatus{}, conflictError("local log fork detected — resolve before starting LoRa sync")
	}
	isMain := st.Authority.Main == l.device

	cb := lora.SyncCallbacks{
		LoadLocal: func() (lora.LocalSyncSnapshot, error) {
			bs, ks, err := l.db.PublicTrust()
			if err != nil {
				return lora.LocalSyncSnapshot{}, err
			}
			curLog, _, err := l.db.RestoreLog(nil)
			if err != nil {
				return lora.LocalSyncSnapshot{}, err
			}
			curSt := core.FoldTournament(curLog, bs)
			// Fail closed using the uncapped forked_devices isolation table!
			fDevs, ferr := l.db.ForkedDevices()
			if ferr != nil {
				return lora.LocalSyncSnapshot{}, fmt.Errorf("read fork isolation state: %w", ferr)
			}
			forked := make(map[core.DeviceID]bool, len(fDevs))
			for _, dev := range fDevs {
				forked[dev] = true
			}
			selfEnr := curSt.Devices[l.device]
			selfAllowed := true
			blockReason := ""
			switch {
			case selfEnr.Role == core.RoleDisplay:
				selfAllowed = false
				blockReason = "display station cannot participate in private LoRa sync"
			case selfEnr.Revoked:
				selfAllowed = false
				blockReason = "station was revoked from this tournament"
			case forked[l.device]:
				selfAllowed = false
				blockReason = "local log fork detected — sync halted"
			}
			mainPub := ks[curSt.Authority.Main]
			if len(mainPub) != ed25519.PublicKeySize {
				mainPub = curSt.Devices[curSt.Authority.Main].PublicKey
			}
			return lora.LocalSyncSnapshot{
				TournamentID:    curSt.Tournament.ID,
				Self:            l.device,
				SelfAllowed:     selfAllowed,
				SelfBlockReason: blockReason,
				PrivKey:         l.key,
				MainID:          curSt.Authority.Main,
				MainPub:         mainPub,
				Vector:          curLog.VersionVector(),
				Digests:         lora.ShortDigests(curLog),
				MissingFor: func(remote core.VersionVector) []core.Event {
					return curLog.Missing(remote)
				},
				Forked: forked,
			}, nil
		},
		LookupPeer: func(peer core.DeviceID) (ed25519.PublicKey, bool) {
			bs, ks, err := l.db.PublicTrust()
			if err != nil {
				return nil, false
			}
			curLog, _, err := l.db.RestoreLog(nil)
			if err != nil {
				return nil, false
			}
			curSt := core.FoldTournament(curLog, bs)
			enr, ok := curSt.Devices[peer]
			if !ok || enr.Revoked || enr.Role == core.RoleDisplay {
				return nil, false
			}
			// Fail closed on fork check error!
			forked, ferr := l.db.IsDeviceForked(peer)
			if ferr != nil || forked {
				return nil, false
			}
			pub := enr.PublicKey
			if len(pub) != ed25519.PublicKeySize {
				pub = ks[peer]
			}
			if len(pub) != ed25519.PublicKeySize {
				return nil, false
			}
			return pub, true
		},
		ImportEvents: func(events []core.Event) (int, error) {
			if len(events) == 0 {
				return 0, nil
			}
			rep, err := l.db.ImportVerified(events)
			if err != nil {
				return 0, err
			}
			if rep.Inserted > 0 {
				s.refreshSummary(sessionID)
				go func() { _, _ = s.ReconcilePendingTransfers(sessionID) }()
			}
			return rep.Inserted, nil
		},
		ReportFork: func(dev core.DeviceID, seq uint64, reason string) error {
			return l.db.RecordFork(store.ForkRecord{
				Device: dev,
				Seq:    seq,
				Reason: reason,
			})
		},
	}

	var rt *lora.RadioTransport
	if isMain {
		rt = lora.StartHub(portPath, sp, dongle, cb)
	} else {
		rt = lora.StartCourtLink(portPath, sp, dongle, cb)
	}
	// Atomically swap into s.loras[sessionID] under s.mu; stop any displaced transport
	// cleanly outside the lock so concurrent starts can never orphan a worker.
	prev := s.loras[sessionID]
	s.loras[sessionID] = rt
	status := rt.Status()
	s.mu.Unlock()

	if prev != nil {
		_ = prev.Stop()
	}
	return status, nil
}

// StopLoRaSync stops any active LoRa radio link for sessionID and closes its port.
func (s *Service) StopLoRaSync(sessionID string) error {
	s.mu.Lock()
	rt := s.loras[sessionID]
	delete(s.loras, sessionID)
	s.mu.Unlock()
	if rt == nil {
		return nil
	}
	return rt.Stop()
}

// LoRaStatus returns the live LoRa radio status for sessionID, or nil if stopped.
func (s *Service) LoRaStatus(sessionID string) *lora.TransportStatus {
	s.mu.Lock()
	rt := s.loras[sessionID]
	s.mu.Unlock()
	if rt == nil {
		return nil
	}
	st := rt.Status()
	return &st
}
