// Package lora implements the pure-Go (CGO_ENABLED=0) Waveshare SX1262 LoRa
// configuration state machine, COBS/fragmentation framing, ephemeral-X25519 +
// AES-256-GCM authenticated transport, 5-tier priority queue, and Radio Rescue
// Mode. It is intentionally separated from the LAN/USB Phase 3 convergence gate.
package lora

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// WaveshareHFBaseMHz is the base frequency of the Waveshare USB-TO-LoRa-HF
// (SX1262, 850-930 MHz) firmware: Freq(MHz) = 850 + Channel for Channel 0..80.
// Factory default is Channel 18 (868 MHz, EU band) — ALWAYS refused for CA/US!
const WaveshareHFBaseMHz = 850.0

// RadioProfile defines the verified RF parameters for a Waveshare USB-TO-LoRa-HF
// (SX1262, firmware Ver1.2) dongle.
type RadioProfile struct {
	Region   string  // Must be "CA915" or "US915" (never EU868 Ch 18 default)
	Channel  int     // Waveshare HF channel 0..80 -> 850+ch MHz; CA/US ISM is 53..77 (903..927 MHz)
	FreqMHz  float64 // Derived: 850 + Channel (validated against 902.5..927.5 MHz)
	SF       int     // Spreading Factor (7..12; default 7 for fast indoor hall sync)
	BWKHz    int     // Bandwidth in kHz: 125 (code 0), 250 (code 1), 500 (code 2)
	CR       int     // Coding Rate 1..4 (1=4/5 .. 4=4/8; default 1 = 4/5)
	PowerDBm int     // TX power in dBm (Waveshare Ver1.2 range: 10..22; default 10 indoor)
	NetID    int     // Network ID 0..255
	LBT      bool    // Listen-Before-Talk (recommended true)
	RSSISufx bool    // Append RSSI byte to data frames (keep false for COBS framing)
}

// CanadianIndoorProfile returns the default Canadian 915 MHz ISM indoor hall
// profile for Waveshare USB-TO-LoRa-HF (SX1262 Ver1.2):
// Channel 65 (915 MHz), SF7, BW 500 kHz (code 2, DTS >= 500 kHz), CR 4/5,
// 10 dBm indoor power, LBT enabled, RSSI suffix OFF.
func CanadianIndoorProfile() RadioProfile {
	return RadioProfile{
		Region:   "CA915",
		Channel:  65, // 850 + 65 = 915 MHz (center of 902-928 MHz ISM band)
		FreqMHz:  WaveshareHFBaseMHz + 65,
		SF:       7,
		BWKHz:    500,
		CR:       1,
		PowerDBm: 10,
		NetID:    0,
		LBT:      true,
		RSSISufx: false,
	}
}

// BWCode maps bandwidth in kHz to Waveshare Ver1.2 AT+BW enum (0=125, 1=250, 2=500).
func (p RadioProfile) BWCode() (int, error) {
	switch p.BWKHz {
	case 125:
		return 0, nil
	case 250:
		return 1, nil
	case 500:
		return 2, nil
	default:
		return -1, fmt.Errorf("invalid bandwidth %d kHz (must be 125, 250, or 500)", p.BWKHz)
	}
}

// Validate enforces Canadian/US 902-928 MHz ISM compliance and explicitly refuses
// the Waveshare factory EU 868 MHz (Ch 18 / 868 MHz) default.
func (p RadioProfile) Validate() error {
	if p.Region != "CA915" && p.Region != "US915" {
		return fmt.Errorf("refusing unapproved radio region %q (must be CA915 or US915)", p.Region)
	}
	if p.Channel < 53 || p.Channel > 77 {
		return fmt.Errorf("refusing out-of-band channel %d (%.0f MHz); Canadian 902-928 MHz ISM requires channel 53..77 (factory EU Ch 18 / 868 MHz is prohibited)", p.Channel, WaveshareHFBaseMHz+float64(p.Channel))
	}
	expectedFreq := WaveshareHFBaseMHz + float64(p.Channel)
	if p.FreqMHz != 0 && (p.FreqMHz < 902.5 || p.FreqMHz > 927.5 || p.FreqMHz != expectedFreq) {
		return fmt.Errorf("refusing frequency %.3f MHz for channel %d (expected %.1f MHz in 902-928 MHz ISM)", p.FreqMHz, p.Channel, expectedFreq)
	}
	if p.SF < 7 || p.SF > 12 {
		return fmt.Errorf("invalid spreading factor SF%d (must be 7..12)", p.SF)
	}
	if _, err := p.BWCode(); err != nil {
		return err
	}
	if p.CR < 1 || p.CR > 4 {
		return fmt.Errorf("invalid coding rate %d (must be 1..4)", p.CR)
	}
	if p.PowerDBm < 10 || p.PowerDBm > 22 {
		return fmt.Errorf("invalid TX power %d dBm (Waveshare Ver1.2 supports 10..22 dBm)", p.PowerDBm)
	}
	if p.NetID < 0 || p.NetID > 255 {
		return fmt.Errorf("invalid NetID %d (must be 0..255)", p.NetID)
	}
	return nil
}

// DongleStatus summarizes the verified hardware state read back via AT+VER and AT+ALLP?.
type DongleStatus struct {
	Firmware string
	SF       int
	BWCode   int
	BWKHz    int
	CR       int
	PowerDBm int
	NetID    int
	LBT      bool
	Mode     int
	TXCh     int
	RXCh     int
	FreqMHz  float64
	RSSISufx bool
	Addr     int
	Baud     int
}

type readDeadliner interface {
	SetReadDeadline(time.Time) error
}

// ConfigureAndVerify executes the real Waveshare USB-TO-LoRa-HF (Ver1.2) AT
// command state machine over rw, applies target, reads back AT+VER and AT+ALLP?,
// refuses to enable transmission unless readback matches target exactly (and is
// strictly inside Canadian 902-928 MHz ISM), and exits back to Stream data mode.
func ConfigureAndVerify(rw io.ReadWriter, target RadioProfile) error {
	_, err := ConfigureAndVerifyStatus(rw, target)
	return err
}

// ConfigureAndVerifyStatus runs ConfigureAndVerify and returns the parsed readback status.
func ConfigureAndVerifyStatus(rw io.ReadWriter, target RadioProfile) (DongleStatus, error) {
	if err := target.Validate(); err != nil {
		return DongleStatus{}, err
	}
	bwCode, err := target.BWCode()
	if err != nil {
		return DongleStatus{}, err
	}

	readUntilDone := func(wait time.Duration) (string, error) {
		var buf bytes.Buffer
		tmp := make([]byte, 512)
		deadline := time.Now().Add(wait)
		for buf.Len() < 4096 {
			rem := time.Until(deadline)
			if rem <= 0 {
				break
			}
			if dl, ok := rw.(readDeadliner); ok {
				_ = dl.SetReadDeadline(time.Now().Add(min(rem, 80*time.Millisecond)))
			}
			n, rerr := rw.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
			}
			if rerr != nil && !errors.Is(rerr, io.EOF) && !isTimeoutErr(rerr) {
				return buf.String(), rerr
			}
			if n > 0 {
				s := buf.String()
				if strings.Contains(s, "\nOK") || strings.HasPrefix(strings.TrimSpace(s), "OK") || strings.Contains(s, "ERROR") {
					// Short drain for trailing \r\n, still propagating real I/O errors.
					if dl, ok := rw.(readDeadliner); ok {
						_ = dl.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
						m, derr := rw.Read(tmp)
						if m > 0 {
							buf.Write(tmp[:m])
						}
						if derr != nil && !errors.Is(derr, io.EOF) && !isTimeoutErr(derr) {
							return buf.String(), derr
						}
					}
					break
				}
				deadline = time.Now().Add(150 * time.Millisecond)
			}
			if rerr != nil {
				if errors.Is(rerr, io.EOF) || isTimeoutErr(rerr) {
					if dlIsNil(rw) {
						break
					}
					continue
				}
				return buf.String(), rerr
			}
		}
		if dl, ok := rw.(readDeadliner); ok {
			_ = dl.SetReadDeadline(time.Time{})
		}
		return buf.String(), nil
	}

	sendAT := func(cmd string) (string, error) {
		if _, err := io.WriteString(rw, cmd); err != nil {
			return "", err
		}
		resp, err := readUntilDone(600 * time.Millisecond)
		if err != nil && resp == "" {
			return "", err
		}
		return resp, nil
	}

	// 1. ALWAYS enter AT command mode via "+++\r\n" FIRST before sending any AT
	// commands — never send "AT+VER" while a factory-default dongle could still be
	// in transparent data mode on EU 868 MHz Ch 18! Require an exact positive
	// AT-entry confirmation ("+++", "OK", or "ENTRY") with no errors or extra lines.
	if _, err := io.WriteString(rw, "+++\r\n"); err != nil {
		return DongleStatus{}, fmt.Errorf("enter AT mode: %w", err)
	}
	enterResp, enterErr := readUntilDone(350 * time.Millisecond)
	if enterErr != nil || !validATEnterResponse(enterResp) {
		return DongleStatus{}, fmt.Errorf("radio did not confirm AT mode entry after +++ (got %q, err=%v) — refusing to transmit further commands", strings.TrimSpace(enterResp), enterErr)
	}

	verResp, err := sendAT("AT+VER\r\n")
	if err != nil {
		return DongleStatus{}, fmt.Errorf("probe AT+VER after +++: %w", err)
	}
	firmware := parseFirmwareVersion(verResp)
	if !strings.HasPrefix(strings.ToLower(firmware), "ver") {
		return DongleStatus{}, fmt.Errorf("device is not a Waveshare SX1262 LoRa dongle (AT+VER returned %q)", strings.TrimSpace(verResp))
	}

	// Read-only identity probe BEFORE writing any AT configuration commands so an
	// unrelated serial peripheral that happens to echo "OK" is never reconfigured.
	preAllp, err := sendAT("AT+ALLP?\r\n")
	if err != nil {
		return DongleStatus{}, fmt.Errorf("read-only AT+ALLP? probe failed: %w", err)
	}
	if _, err := parseAllParams(preAllp); err != nil {
		return DongleStatus{}, fmt.Errorf("device did not respond with Waveshare +ALLP parameters (refusing to reconfigure unrelated serial port): %w", err)
	}

	// 2. Apply validated Canadian 915 MHz profile on Waveshare Ver1.2.
	cmds := []string{
		fmt.Sprintf("AT+SF=%d\r\n", target.SF),
		fmt.Sprintf("AT+BW=%d\r\n", bwCode),
		fmt.Sprintf("AT+CR=%d\r\n", target.CR),
		fmt.Sprintf("AT+PWR=%d\r\n", target.PowerDBm),
		fmt.Sprintf("AT+NETID=%d\r\n", target.NetID),
		fmt.Sprintf("AT+LBT=%d\r\n", boolInt(target.LBT)),
		"AT+MODE=1\r\n", // Stream transparent mode for COBS framing
		fmt.Sprintf("AT+TXCH=%d\r\n", target.Channel),
		fmt.Sprintf("AT+RXCH=%d\r\n", target.Channel),
		fmt.Sprintf("AT+RSSI=%d\r\n", boolInt(target.RSSISufx)),
	}
	for _, cmd := range cmds {
		res, err := sendAT(cmd)
		if err != nil {
			return DongleStatus{}, fmt.Errorf("command %q failed: %w", strings.TrimSpace(cmd), err)
		}
		if strings.Contains(strings.ToUpper(res), "ERROR") || !strings.Contains(strings.ToUpper(res), "OK") {
			return DongleStatus{}, fmt.Errorf("radio rejected %q: %q", strings.TrimSpace(cmd), strings.TrimSpace(res))
		}
	}

	// 3. Read back ALL parameters via AT+ALLP? and verify exact match (refusing EU 868 MHz!).
	allpResp, err := sendAT("AT+ALLP?\r\n")
	if err != nil {
		return DongleStatus{}, fmt.Errorf("read back AT+ALLP?: %w", err)
	}
	st, err := parseAllParams(allpResp)
	if err != nil {
		return DongleStatus{}, fmt.Errorf("parse AT+ALLP? (%q): %w", strings.TrimSpace(allpResp), err)
	}
	st.Firmware = firmware

	if st.TXCh < 53 || st.TXCh > 77 || st.RXCh < 53 || st.RXCh > 77 {
		return DongleStatus{}, fmt.Errorf("refusing transmit: radio reported TXCH=%d RXCH=%d (%.0f MHz), outside Canadian 902-928 MHz ISM", st.TXCh, st.RXCh, st.FreqMHz)
	}
	if st.TXCh != target.Channel || st.RXCh != target.Channel ||
		st.SF != target.SF || st.BWCode != bwCode || st.CR != target.CR ||
		st.PowerDBm != target.PowerDBm || st.NetID != target.NetID ||
		st.LBT != target.LBT || st.Mode != 1 || st.RSSISufx != target.RSSISufx {
		return DongleStatus{}, fmt.Errorf("radio config readback mismatch: got %+v, want ch=%d SF=%d BWCode=%d CR=%d PWR=%d NetID=%d LBT=%v Mode=1 RSSI=%v",
			st, target.Channel, target.SF, bwCode, target.CR, target.PowerDBm, target.NetID, target.LBT, target.RSSISufx)
	}

	// 4. Exit AT command mode (saves settings and switches to transparent data mode).
	exitResp, err := sendAT("AT+EXIT\r\n")
	if err != nil {
		return DongleStatus{}, fmt.Errorf("exit AT mode: %w", err)
	}
	if strings.Contains(strings.ToUpper(exitResp), "ERROR") {
		return DongleStatus{}, fmt.Errorf("AT+EXIT rejected: %q", strings.TrimSpace(exitResp))
	}
	// Give real hardware time to finish its post-AT+EXIT MCU reboot into data mode
	// (measured ~1.5s on Waveshare USB-TO-LoRa-HF Ver1.2).
	if !dlIsNil(rw) {
		time.Sleep(1500 * time.Millisecond)
		_, _ = readUntilDone(150 * time.Millisecond)
	}
	return st, nil
}

func validATEnterResponse(resp string) bool {
	seenValid := false
	for _, rawLine := range strings.Split(resp, "\n") {
		line := strings.ToUpper(strings.TrimSpace(rawLine))
		if line == "" {
			continue
		}
		if line == "+++" || line == "OK" || line == "ENTRY" {
			seenValid = true
			continue
		}
		// Any other line (e.g., "ERROR", "ENTRY FAILED", "NOT OK") fails closed.
		return false
	}
	return seenValid
}

func parseFirmwareVersion(resp string) string {
	for _, line := range strings.Split(resp, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.EqualFold(s, "AT+VER") || strings.EqualFold(s, "OK") {
			continue
		}
		return s
	}
	return "unknown"
}

// parseAllParams parses Waveshare Ver1.2 AT+ALLP? output:
// +ALLP=SF,BWCode,CR,PWR,NETID,LBT,MODE,TXCH,RXCH,RSSI,ADDR,PORT,"8N1",BAUD,KEY
func parseAllParams(resp string) (DongleStatus, error) {
	var raw string
	for _, line := range strings.Split(resp, "\n") {
		s := strings.TrimSpace(line)
		if idx := strings.Index(s, "+ALLP="); idx >= 0 {
			raw = strings.TrimSpace(s[idx+len("+ALLP="):])
			break
		}
	}
	if raw == "" {
		return DongleStatus{}, errors.New("missing +ALLP= line in readback")
	}
	parts := strings.Split(raw, ",")
	if len(parts) < 11 {
		return DongleStatus{}, fmt.Errorf("expected >=11 fields in +ALLP, got %d (%q)", len(parts), raw)
	}
	atoi := func(i int) (int, error) {
		return strconv.Atoi(strings.TrimSpace(parts[i]))
	}
	sf, err := atoi(0)
	if err != nil {
		return DongleStatus{}, err
	}
	bwCode, err := atoi(1)
	if err != nil {
		return DongleStatus{}, err
	}
	cr, err := atoi(2)
	if err != nil {
		return DongleStatus{}, err
	}
	pwr, err := atoi(3)
	if err != nil {
		return DongleStatus{}, err
	}
	netID, err := atoi(4)
	if err != nil {
		return DongleStatus{}, err
	}
	lbt, err := atoi(5)
	if err != nil {
		return DongleStatus{}, err
	}
	mode, err := atoi(6)
	if err != nil {
		return DongleStatus{}, err
	}
	txch, err := atoi(7)
	if err != nil {
		return DongleStatus{}, err
	}
	rxch, err := atoi(8)
	if err != nil {
		return DongleStatus{}, err
	}
	rssi, err := atoi(9)
	if err != nil {
		return DongleStatus{}, err
	}
	addr, err := atoi(10)
	if err != nil {
		return DongleStatus{}, err
	}
	baud := 115200
	if len(parts) >= 14 {
		if b, berr := atoi(13); berr == nil {
			baud = b
		}
	}
	bwKHz := 0
	switch bwCode {
	case 0:
		bwKHz = 125
	case 1:
		bwKHz = 250
	case 2:
		bwKHz = 500
	}
	return DongleStatus{
		SF:       sf,
		BWCode:   bwCode,
		BWKHz:    bwKHz,
		CR:       cr,
		PowerDBm: pwr,
		NetID:    netID,
		LBT:      lbt != 0,
		Mode:     mode,
		TXCh:     txch,
		RXCh:     rxch,
		FreqMHz:  WaveshareHFBaseMHz + float64(txch),
		RSSISufx: rssi != 0,
		Addr:     addr,
		Baud:     baud,
	}, nil
}

func dlIsNil(rw io.ReadWriter) bool {
	_, ok := rw.(readDeadliner)
	return !ok
}

func isTimeoutErr(err error) bool {
	var te interface{ Timeout() bool }
	return errors.As(err, &te) && te.Timeout()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
