package lora

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// winUSBEnumPort describes one port entry read from
// HKLM\SYSTEM\CurrentControlSet\Enum\USB\<HardwareKey>\<Instance>\Device Parameters.
type winUSBEnumPort struct {
	HardwareKey string
	Instance    string
	PortName    string
}

// isWindowsCH343HardwareKey matches WCH CH343 Waveshare USB-TO-LoRa-HF keys
// (VID 0x1A86 / PID 0x55D3), including composite MI_00 interface entries.
func isWindowsCH343HardwareKey(key string) bool {
	u := strings.ToUpper(strings.TrimSpace(key))
	if u == "VID_1A86&PID_55D3" {
		return true
	}
	return strings.HasPrefix(u, "VID_1A86&PID_55D3&")
}

// isWindowsUSBSerialDevice rejects legacy motherboard (\Device\Serial0) and
// Bluetooth (\Device\BthModem0) COM devices so only USB serial drivers match.
func isWindowsUSBSerialDevice(devName string) bool {
	u := strings.ToUpper(strings.TrimSpace(devName))
	if u == "" {
		return false
	}
	for _, token := range []string{"USBSER", "VCP", "CH34", "WCH", "USB", "CDC"} {
		if strings.Contains(u, token) {
			return true
		}
	}
	return false
}

// filterWindowsCH343Ports intersects active Windows SERIALCOMM entries
// (kernelDeviceName -> "COMx") with Enum\USB VID_1A86&PID_55D3 PortName records
// so only currently plugged-in Waveshare CH343 dongles are listed (fail-closed).
func filterWindowsCH343Ports(active map[string]string, enumEntries []winUSBEnumPort) []PortInfo {
	if len(active) == 0 || len(enumEntries) == 0 {
		return nil
	}
	// Map uppercase COMx -> active USB serial device name.
	activeUSB := make(map[string]string, len(active))
	for devName, comVal := range active {
		if !isWindowsUSBSerialDevice(devName) {
			continue
		}
		com := strings.ToUpper(strings.TrimSpace(comVal))
		if !strings.HasPrefix(com, "COM") || len(com) < 4 {
			continue
		}
		activeUSB[com] = devName
	}
	if len(activeUSB) == 0 {
		return nil
	}

	byCOM := map[string]PortInfo{}
	for _, entry := range enumEntries {
		if !isWindowsCH343HardwareKey(entry.HardwareKey) {
			continue
		}
		com := strings.ToUpper(strings.TrimSpace(entry.PortName))
		if _, ok := activeUSB[com]; !ok {
			continue
		}
		serial := strings.TrimSpace(entry.Instance)
		label := fmt.Sprintf("%s (Waveshare LoRa CH343)", com)
		cleanSerial := serial != "" && !strings.Contains(serial, "&")
		if cleanSerial {
			label = fmt.Sprintf("%s (Waveshare LoRa %s)", com, serial)
		}
		cand := PortInfo{
			Path:   com,
			Label:  label,
			Serial: serial,
		}
		if prev, exists := byCOM[com]; exists {
			prevClean := prev.Serial != "" && !strings.Contains(prev.Serial, "&")
			if prevClean && !cleanSerial {
				continue
			}
			if prevClean == cleanSerial && prev.Serial <= cand.Serial {
				continue
			}
		}
		byCOM[com] = cand
	}
	out := make([]PortInfo, 0, len(byCOM))
	for _, p := range byCOM {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		return compareCOMPorts(out[i].Path, out[j].Path)
	})
	return out
}

func compareCOMPorts(a, b string) bool {
	na, oka := parseCOMNumber(a)
	nb, okb := parseCOMNumber(b)
	if oka && okb && na != nb {
		return na < nb
	}
	return a < b
}

func parseCOMNumber(port string) (int, bool) {
	u := strings.ToUpper(strings.TrimSpace(port))
	if !strings.HasPrefix(u, "COM") {
		return 0, false
	}
	n, err := strconv.Atoi(u[3:])
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}
