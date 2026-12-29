// Command lora-bench is a standalone pure-Go (CGO_ENABLED=0) hardware benching
// tool for Waveshare USB-TO-LoRa-HF (SX1262, Ver1.2) 915 MHz dongles.
//
// Modes:
//   - profile:   Validate the Canadian 915 MHz ISM profile without touching hardware.
//   - scan:      List candidate CH343 serial ports without probing unrelated peripherals.
//   - verify:    Configure a dongle to Canadian 915 MHz (Ch 65 = 915 MHz, BW 500 kHz,
//     LBT on), read back AT+VER and AT+ALLP?, and exit back to data mode.
//   - responder: Run on the Head Table machine (e.g. Linux/parogee); accepts an
//     ephemeral X25519 + Ed25519 handshake over real RF, decrypts/reassembles
//     AES-256-GCM batches, and replies with authenticated FrameDurableACKs.
//   - bench:     Run on a Court machine (e.g. macOS); handshakes over real RF with
//     responder and benchmarks heartbeat, 505 B MatchEnded, and 2000 B draw
//     payloads with RTT and drop/retry stats.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
)

// Fixed deterministic bench identities (used ONLY by cmd/lora-bench for RF testing).
var (
	benchTournament = core.EntityID("b0000000-0000-4000-8000-000000000001")
	mainPriv        = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0xA1}, ed25519.SeedSize))
	mainPub         = mainPriv.Public().(ed25519.PublicKey)
	mainID          = core.DerivedDeviceID(mainPub)
	courtPriv       = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0xB2}, ed25519.SeedSize))
	courtPub        = courtPriv.Public().(ed25519.PublicKey)
	courtID         = core.DerivedDeviceID(courtPub)
)

func main() {
	port := flag.String("port", "", "serial port device path (auto-selects first CH343 dongle if empty)")
	mode := flag.String("mode", "profile", "bench mode: profile | scan | verify | responder | bench")
	channel := flag.Int("channel", 65, "Waveshare HF channel 53..77 (Freq = 850 + ch MHz; 65 = 915 MHz)")
	sf := flag.Int("sf", 7, "LoRa spreading factor (7..12)")
	bw := flag.Int("bw", 500, "LoRa bandwidth in kHz (125, 250, 500)")
	power := flag.Int("power", 10, "TX power in dBm (10..22; 10 dBm recommended for indoor desk tests)")
	netID := flag.Int("netid", 0, "LoRa network ID (0..255)")
	count := flag.Int("count", 10, "number of 505 B MatchEnded payloads to send in bench mode")
	duration := flag.Duration("duration", 60*time.Second, "how long responder stays listening")
	flag.Parse()

	if *mode == "scan" {
		ports, err := lora.DiscoverPorts()
		if err != nil {
			fmt.Fprintf(os.Stderr, "scan failed: %v\n", err)
			os.Exit(1)
		}
		if len(ports) == 0 {
			fmt.Println("No candidate WCH CH343 LoRa ports found.")
			return
		}
		for _, p := range ports {
			fmt.Printf("%s  (serial=%s, label=%s)\n", p.Path, p.Serial, p.Label)
		}
		return
	}

	prof := lora.CanadianIndoorProfile()
	prof.Channel = *channel
	prof.FreqMHz = lora.WaveshareHFBaseMHz + float64(*channel)
	prof.SF = *sf
	prof.BWKHz = *bw
	prof.PowerDBm = *power
	prof.NetID = *netID

	if err := prof.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "REFUSED: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Validated Canadian profile: region=%s freq=%.0f MHz (ch=%d) SF%d BW=%dkHz CR=4/%d pwr=%ddBm LBT=%v rssi=%v\n",
		prof.Region, prof.FreqMHz, prof.Channel, prof.SF, prof.BWKHz, prof.CR+4, prof.PowerDBm, prof.LBT, prof.RSSISufx)

	if *mode == "profile" {
		return
	}

	devPath := *port
	if devPath == "" {
		ports, err := lora.DiscoverPorts()
		if err != nil || len(ports) == 0 {
			fmt.Fprintln(os.Stderr, "No LoRa dongle found. Specify -port <device>.")
			os.Exit(2)
		}
		if len(ports) > 1 {
			fmt.Fprintln(os.Stderr, "Multiple serial ports detected — specify -port <device> explicitly:")
			for _, p := range ports {
				fmt.Fprintf(os.Stderr, "  %s (%s)\n", p.Path, p.Label)
			}
			os.Exit(2)
		}
		devPath = ports[0].Path
		fmt.Printf("Auto-selected LoRa port: %s\n", devPath)
	}

	sp, err := lora.OpenSerial(devPath, 115200)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Open serial port %s: %v\n", devPath, err)
		os.Exit(1)
	}
	defer func() { _ = sp.Close() }()

	st, err := lora.ConfigureAndVerifyStatus(sp, prof)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Dongle verification failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Dongle verified: fw=%s freq=%.0f MHz (TXCH=%d RXCH=%d) SF%d BW=%dkHz CR=4/%d PWR=%ddBm LBT=%v Mode=%d\n",
		st.Firmware, st.FreqMHz, st.TXCh, st.RXCh, st.SF, st.BWKHz, st.CR+4, st.PowerDBm, st.LBT, st.Mode)

	switch *mode {
	case "verify":
		return
	case "responder":
		if err := runResponder(sp, *duration); err != nil {
			fmt.Fprintf(os.Stderr, "responder error: %v\n", err)
			os.Exit(1)
		}
	case "bench":
		if err := runBench(sp, *count); err != nil {
			fmt.Fprintf(os.Stderr, "bench error: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", *mode)
		os.Exit(2)
	}
}

func runResponder(sp lora.SerialPort, dur time.Duration) error {
	wr := lora.NewWireReader(sp)
	deadline := time.Now().Add(dur)
	fmt.Printf("Responder (Head Table %s) listening over 915 MHz RF for %s...\n", mainID, dur)

	var sess *lora.LinkSession
	var reasm *lora.Reassembler
	ackedMsgs := map[uint32][32]byte{}
	rxFrames, rxMessages, dups := 0, 0, 0

	for time.Now().Before(deadline) {
		pkt, err := wr.ReadPacket(500 * time.Millisecond)
		if err != nil {
			continue
		}
		if len(pkt) == 0 {
			continue
		}
		switch pkt[0] {
		case lora.WireTagHello:
			cHello, err := lora.UnmarshalHello(pkt)
			if err != nil {
				fmt.Printf("  [warn] bad hello: %v\n", err)
				continue
			}
			mEph, mHello, err := lora.NewHandshake(benchTournament, mainID, courtID, mainPriv)
			if err != nil {
				return err
			}
			newSess, err := lora.EstablishSession(benchTournament, mainID, courtID, true, mEph, mHello, cHello, courtPub)
			if err != nil {
				fmt.Printf("  [warn] handshake rejected: %v\n", err)
				continue
			}
			sess = newSess
			reasm = lora.NewReassembler()
			clear(ackedMsgs)
			wireHello, err := lora.MarshalHello(mHello)
			if err != nil {
				return err
			}
			// Small turnaround delay so half-duplex peer switches from TX to RX.
			time.Sleep(40 * time.Millisecond)
			if err := lora.WriteWirePacket(sp, wireHello); err != nil {
				return err
			}
			fmt.Printf("  [handshake] authenticated X25519 session %x with %s\n", sess.SessionID(), cHello.Sender)

		case lora.WireTagSealed:
			if sess == nil {
				continue
			}
			sf, err := lora.UnmarshalSealedFrame(pkt)
			if err != nil {
				fmt.Printf("  [warn] bad sealed frame: %v\n", err)
				continue
			}
			plain, outcome, err := sess.Open(sf)
			if err != nil {
				fmt.Printf("  [warn] AEAD auth failed seq=%d: %v\n", sf.Seq, err)
				continue
			}
			rxFrames++
			if outcome == lora.ReplayDuplicate {
				dups++
				// Re-ACK already completed messages if our ACK was lost over RF.
				if digest, ok := ackedMsgs[sf.MsgID]; ok {
					sendAck(sp, sess, lora.FrameDurableACK, sf.MsgID, digest[:8])
				} else {
					sendAck(sp, sess, lora.FrameTransportACK, sf.MsgID, uint32Bytes(uint32(sf.FragIdx)))
				}
				continue
			}
			if outcome != lora.ReplayAccept {
				continue
			}
			full, done, err := reasm.Add(sf.MsgID, sf.FragIdx, sf.FragCount, plain)
			if err != nil {
				fmt.Printf("  [warn] reassembly error msg=%d: %v\n", sf.MsgID, err)
				continue
			}
			time.Sleep(25 * time.Millisecond)
			if done {
				rxMessages++
				digest := sha256.Sum256(full)
				ackedMsgs[sf.MsgID] = digest
				sendAck(sp, sess, lora.FrameDurableACK, sf.MsgID, digest[:8])
				fmt.Printf("  [rx] msg=%d (%d B, %d frags) sha256=%x -> DurableACK sent\n",
					sf.MsgID, len(full), sf.FragCount, digest[:4])
			} else {
				sendAck(sp, sess, lora.FrameTransportACK, sf.MsgID, uint32Bytes(uint32(sf.FragIdx)))
			}
		}
	}
	fmt.Printf("Responder done: frames=%d messages=%d duplicates=%d\n", rxFrames, rxMessages, dups)
	return nil
}

func sendAck(sp lora.SerialPort, sess *lora.LinkSession, ft lora.FrameType, msgID uint32, body []byte) {
	ackFrame, err := sess.Seal(ft, msgID, 0, 1, body)
	if err != nil {
		return
	}
	_ = lora.WriteWirePacket(sp, lora.MarshalSealedFrame(ackFrame))
}

func uint32Bytes(v uint32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return b[:]
}

func runBench(sp lora.SerialPort, resultCount int) error {
	wr := lora.NewWireReader(sp)
	fmt.Printf("Bench (Court %s -> Head Table %s) starting ephemeral X25519 handshake...\n", courtID, mainID)

	// 1. Ephemeral X25519 + Ed25519 handshake over real RF (up to 5 attempts).
	cEph, cHello, err := lora.NewHandshake(benchTournament, courtID, mainID, courtPriv)
	if err != nil {
		return err
	}
	wireHello, err := lora.MarshalHello(cHello)
	if err != nil {
		return err
	}
	var sess *lora.LinkSession
	hsStart := time.Now()
	for attempt := 1; attempt <= 5; attempt++ {
		if err := lora.WriteWirePacket(sp, wireHello); err != nil {
			return err
		}
		pkt, err := wr.ReadPacket(2 * time.Second)
		if err != nil || len(pkt) == 0 || pkt[0] != lora.WireTagHello {
			fmt.Printf("  [handshake] attempt %d timed out, retrying...\n", attempt)
			continue
		}
		mHello, err := lora.UnmarshalHello(pkt)
		if err != nil {
			fmt.Printf("  [handshake] bad reply: %v\n", err)
			continue
		}
		sess, err = lora.EstablishSession(benchTournament, courtID, mainID, false, cEph, cHello, mHello, mainPub)
		if err != nil {
			return fmt.Errorf("establish session: %w", err)
		}
		fmt.Printf("  [handshake] OK in %s (session=%x, attempt=%d)\n", time.Since(hsStart).Round(time.Millisecond), sess.SessionID(), attempt)
		break
	}
	if sess == nil {
		return fmt.Errorf("handshake timed out after 5 attempts — is responder running on the other dongle?")
	}

	// 2. Run real Shinpanda payload profiles:
	//    - 1× 64 B heartbeat
	//    - N× 505 B median MatchEnded event
	//    - 2× 2000 B stage draw batch (16 fragments — max LoRa batch size)
	type job struct {
		label string
		size  int
	}
	jobs := []job{{label: "heartbeat", size: 64}}
	for i := 0; i < resultCount; i++ {
		jobs = append(jobs, job{label: "MatchEnded", size: 505})
	}
	jobs = append(jobs, job{label: "StageDraw", size: 2000}, job{label: "StageDraw", size: 2000})

	var msgID uint32
	var matchRTTs []time.Duration
	totalBytes := 0
	totalRetries := 0
	benchStart := time.Now()

	for _, j := range jobs {
		msgID++
		payload := make([]byte, j.size)
		for i := range payload {
			payload[i] = byte((int(msgID)*31 + i*17) & 0xFF)
		}
		wantDigest := sha256.Sum256(payload)
		chunks, err := lora.SplitFragments(payload)
		if err != nil {
			return err
		}

		msgStart := time.Now()
		msgRetries := 0
		for idx, chunk := range chunks {
			frame, err := sess.Seal(lora.FrameData, msgID, uint8(idx), uint8(len(chunks)), chunk)
			if err != nil {
				return err
			}
			wire := lora.MarshalSealedFrame(frame)
			lastFrag := idx == len(chunks)-1

			acked := false
			for attempt := 1; attempt <= 5; attempt++ {
				if attempt > 1 {
					msgRetries++
					totalRetries++
				}
				if err := lora.WriteWirePacket(sp, wire); err != nil {
					return err
				}
				pkt, err := wr.ReadPacket(1500 * time.Millisecond)
				if err != nil || len(pkt) == 0 || pkt[0] != lora.WireTagSealed {
					continue
				}
				rf, err := lora.UnmarshalSealedFrame(pkt)
				if err != nil {
					continue
				}
				plain, outcome, err := sess.Open(rf)
				if err != nil || outcome != lora.ReplayAccept {
					continue
				}
				if rf.MsgID != msgID {
					continue
				}
				if lastFrag && rf.Type == lora.FrameDurableACK && bytes.Equal(plain, wantDigest[:8]) {
					acked = true
					break
				}
				if !lastFrag && rf.Type == lora.FrameTransportACK {
					acked = true
					break
				}
			}
			if !acked {
				return fmt.Errorf("msg %d (%s) frag %d/%d failed after 5 attempts", msgID, j.label, idx+1, len(chunks))
			}
		}
		rtt := time.Since(msgStart)
		totalBytes += len(payload)
		if j.label == "MatchEnded" {
			matchRTTs = append(matchRTTs, rtt)
		}
		fmt.Printf("  [ok] msg=%2d %-10s %4d B (%2d frags)  RTT=%6s  retries=%d  sha256=%x\n",
			msgID, j.label, len(payload), len(chunks), rtt.Round(time.Millisecond), msgRetries, wantDigest[:4])
	}

	elapsed := time.Since(benchStart)
	slices.Sort(matchRTTs)
	fmt.Println("\n=== OVER-THE-AIR 915 MHz LORA BENCH SUMMARY ===")
	fmt.Printf("Total delivered: %d messages (%d B plaintext, 100%% AES-256-GCM + SHA-256 verified)\n", len(jobs), totalBytes)
	fmt.Printf("Total retries:   %d   Elapsed: %s   Effective goodput: %.1f B/s\n", totalRetries, elapsed.Round(time.Millisecond), float64(totalBytes)/elapsed.Seconds())
	if len(matchRTTs) > 0 {
		p50 := matchRTTs[len(matchRTTs)/2]
		p95 := matchRTTs[(len(matchRTTs)*95)/100]
		if p95 == 0 {
			p95 = matchRTTs[len(matchRTTs)-1]
		}
		fmt.Printf("505 B MatchEnded durable RTT: min=%s  p50=%s  p95=%s  max=%s  (target p95 < 3s)\n",
			matchRTTs[0].Round(time.Millisecond), p50.Round(time.Millisecond), p95.Round(time.Millisecond), matchRTTs[len(matchRTTs)-1].Round(time.Millisecond))
	}
	return nil
}
