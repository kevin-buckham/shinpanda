// Package lora implements the pure-Go (CGO_ENABLED=0) Waveshare SX1262 LoRa
// configuration state machine, COBS/fragmentation framing, ephemeral-X25519 +
// AES-256-GCM authenticated transport, 5-tier priority queue, and Radio Rescue
// Mode. It is intentionally separated from the LAN/USB Phase 3 convergence gate.
package lora

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// RadioProfile defines the verified RF parameters for a Waveshare USB-TO-LoRa-xF (SX1262) dongle.
type RadioProfile struct {
	Region   string // Must be "CA915" / "US915" (never EU868 Ch 18 default)
	Channel  int    // 915 MHz ISM channel (e.g. 0..63; 18 on EU868 is 868.125 MHz -> REFUSED!)
	FreqMHz  float64
	SF       int // Spreading Factor (7..12; default 7 for fast indoor hall sync)
	BWKHz    int // Bandwidth in kHz (125, 250, 500; default 250)
	CR       int // Coding Rate 1..4 (4/5..4/8; default 1 = 4/5)
	PowerDBm int // TX power in dBm (e.g. 14..22; indoor hall default 14 dBm)
	RSSISufx bool
}

// CanadianIndoorProfile returns the default Canadian ISED RSS-247 indoor hall
// profile for Waveshare SX1262 915 MHz dongles (SF7 / 250 kHz / 4/5, RSSI suffix OFF).
func CanadianIndoorProfile() RadioProfile {
	return RadioProfile{
		Region:   "CA915",
		Channel:  10, // 915.0 + 10*0.2 = 917.0 MHz (well inside 902–928 MHz ISM band)
		FreqMHz:  917.0,
		SF:       7,
		BWKHz:    250,
		CR:       1,
		PowerDBm: 14,
		RSSISufx: false,
	}
}

// Validate enforces Canadian 902-928 MHz ISM compliance and explicitly refuses
// the Waveshare factory EU 868 MHz (Ch 18 / 868.125 MHz) default.
func (p RadioProfile) Validate() error {
	if p.Region != "CA915" && p.Region != "US915" {
		return fmt.Errorf("refusing unapproved radio region %q (must be CA915 or US915)", p.Region)
	}
	if p.FreqMHz < 902.5 || p.FreqMHz > 927.5 {
		return fmt.Errorf("refusing out-of-band frequency %.3f MHz (Canadian ISM 902-928 MHz required; factory EU 868 MHz default is prohibited)", p.FreqMHz)
	}
	if p.SF < 7 || p.SF > 12 {
		return fmt.Errorf("invalid spreading factor SF%d (must be 7..12)", p.SF)
	}
	if p.BWKHz != 125 && p.BWKHz != 250 && p.BWKHz != 500 {
		return fmt.Errorf("invalid bandwidth %d kHz (must be 125, 250, or 500)", p.BWKHz)
	}
	if p.CR < 1 || p.CR > 4 {
		return fmt.Errorf("invalid coding rate %d (must be 1..4)", p.CR)
	}
	if p.PowerDBm < 2 || p.PowerDBm > 22 {
		return fmt.Errorf("invalid TX power %d dBm (must be 2..22)", p.PowerDBm)
	}
	return nil
}

// ConfigureAndVerify executes the Waveshare AT / +++ command sequence over rw,
// applies target, reads back the active parameters, and refuses to enable
// transmission unless readback matches target exactly (and is not EU 868 MHz).
func ConfigureAndVerify(rw io.ReadWriter, target RadioProfile) error {
	if err := target.Validate(); err != nil {
		return err
	}
	r := bufio.NewReader(rw)
	send := func(cmd string) (string, error) {
		if _, err := io.WriteString(rw, cmd); err != nil {
			return "", err
		}
		// Bound serial response reads BEFORE allocating to prevent unbounded memory growth.
		limited := bufio.NewReader(io.LimitReader(r, 256))
		line, err := limited.ReadString('\n')
		if err != nil && len(line) == 0 {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}

	// 1. Enter AT command mode ("+++")
	resp, err := send("+++")
	if err != nil {
		return fmt.Errorf("enter AT mode: %w", err)
	}
	if !strings.Contains(strings.ToUpper(resp), "OK") && !strings.Contains(strings.ToUpper(resp), "ENTRY") {
		return fmt.Errorf("unexpected AT entry response %q", resp)
	}

	// 2. Apply validated Canadian profile (explicitly disabling RSSI suffix initially)
	cmds := []string{
		fmt.Sprintf("AT+CH=%d\r\n", target.Channel),
		fmt.Sprintf("AT+SF=%d\r\n", target.SF),
		fmt.Sprintf("AT+BW=%d\r\n", target.BWKHz),
		fmt.Sprintf("AT+CR=%d\r\n", target.CR),
		fmt.Sprintf("AT+PWR=%d\r\n", target.PowerDBm),
		fmt.Sprintf("AT+RSSI=%d\r\n", boolInt(target.RSSISufx)),
	}
	for _, cmd := range cmds {
		res, err := send(cmd)
		if err != nil {
			return fmt.Errorf("command %q failed: %w", strings.TrimSpace(cmd), err)
		}
		if strings.Contains(strings.ToUpper(res), "ERR") {
			return fmt.Errorf("radio rejected %q: %s", strings.TrimSpace(cmd), res)
		}
	}

	// Read back active config with bounded line length and parse exact key=value tokens.
	readback, err := send("AT+CFG?\r\n")
	if err != nil {
		return fmt.Errorf("read back radio config: %w", err)
	}
	if len(readback) > 256 {
		return errors.New("radio config readback exceeded safety limit")
	}
	kv := map[string]string{}
	for _, part := range strings.Split(readback, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok {
			kv[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	freqStr, hasFreq := kv["FREQ"]
	if !hasFreq {
		return fmt.Errorf("radio config readback %q missing FREQ — refusing transmit", readback)
	}
	gotFreq, err := strconv.ParseFloat(freqStr, 64)
	if err != nil || math.IsNaN(gotFreq) || math.IsInf(gotFreq, 0) || math.Abs(gotFreq-target.FreqMHz) > 0.001 || gotFreq < 902.5 || gotFreq > 927.5 {
		return fmt.Errorf("refusing transmit: radio reported frequency %q MHz, want %.3f MHz (Canadian 902-928 MHz)", freqStr, target.FreqMHz)
	}
	wantKV := map[string]string{
		"CH":   fmt.Sprintf("%d", target.Channel),
		"SF":   fmt.Sprintf("%d", target.SF),
		"BW":   fmt.Sprintf("%d", target.BWKHz),
		"CR":   fmt.Sprintf("%d", target.CR),
		"PWR":  fmt.Sprintf("%d", target.PowerDBm),
		"RSSI": fmt.Sprintf("%d", boolInt(target.RSSISufx)),
	}
	for k, want := range wantKV {
		if kv[k] != want {
			return fmt.Errorf("radio config readback %q has %s=%q, want %q — refusing transmit", readback, k, kv[k], want)
		}
	}

	// 4. Exit AT command mode back to transparent data mode.
	if _, err := send("AT+EXIT\r\n"); err != nil {
		return fmt.Errorf("exit AT mode: %w", err)
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
