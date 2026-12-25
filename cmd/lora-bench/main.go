// Command lora-bench is a standalone pure-Go (CGO_ENABLED=0) hardware benching
// tool for Waveshare USB-TO-LoRa-xF (SX1262) 915 MHz dongles. It verifies the
// Canadian ISED RSS-247 profile (refusing the factory EU 868 MHz Ch 18 default)
// and benchmarks COBS + AES-256-GCM framing before shadow tournament runs.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/kevin-buckham/shinpanda/internal/lora"
)

func main() {
	port := flag.String("port", "", "serial port device path (e.g. /dev/cu.usbserial-0001 or COM4)")
	mode := flag.String("mode", "profile", "bench mode: profile (validate CA915 profile) or verify (configure + readback dongle)")
	channel := flag.Int("channel", 10, "915 MHz channel number")
	sf := flag.Int("sf", 7, "LoRa spreading factor (7..12)")
	bw := flag.Int("bw", 250, "LoRa bandwidth in kHz (125, 250, 500)")
	power := flag.Int("power", 14, "TX power in dBm (2..22)")
	flag.Parse()

	prof := lora.CanadianIndoorProfile()
	prof.Channel = *channel
	prof.FreqMHz = 915.0 + float64(*channel)*0.2
	prof.SF = *sf
	prof.BWKHz = *bw
	prof.PowerDBm = *power

	if err := prof.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "REFUSED: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Validated Canadian profile: region=%s freq=%.1f MHz ch=%d SF%d BW=%dkHz CR=4/%d pwr=%ddBm rssi_suffix=%v\n",
		prof.Region, prof.FreqMHz, prof.Channel, prof.SF, prof.BWKHz, prof.CR+4, prof.PowerDBm, prof.RSSISufx)

	if *mode == "profile" {
		return
	}
	if *port == "" {
		fmt.Fprintln(os.Stderr, "Specify -port <device> to configure and verify a connected Waveshare SX1262 dongle.")
		os.Exit(2)
	}
	f, err := os.OpenFile(*port, os.O_RDWR, 0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Open serial port %s: %v\n", *port, err)
		os.Exit(1)
	}
	defer func() { _ = f.Close() }()
	if err := lora.ConfigureAndVerify(f, prof); err != nil {
		fmt.Fprintf(os.Stderr, "Dongle verification failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Dongle verified and configured for Canadian 915 MHz indoor hall operation.")
}
