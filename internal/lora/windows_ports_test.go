package lora

import "testing"

func TestFilterWindowsCH343Ports(t *testing.T) {
	active := map[string]string{
		`\Device\Serial0`:   "COM1",  // legacy motherboard RS-232
		`\Device\BthModem0`: "COM2",  // Bluetooth virtual COM
		`\Device\USBSER000`: "COM12", // active Waveshare CH343 via inbox usbser.sys
		`\Device\CH343SER0`: "COM4",  // active Waveshare CH343 via WCH driver
		`\Device\VCP0`:      "COM5",  // active FTDI adapter (different VID/PID)
	}
	enumEntries := []winUSBEnumPort{
		// Unplugged historical CH343 dongle (not in SERIALCOMM) -> excluded.
		{HardwareKey: "VID_1A86&PID_55D3&MI_00", Instance: "7&1111111&0&0000", PortName: "COM9"},
		// Active CH343 via composite CDC ACM (inbox usbser.sys) -> included.
		{HardwareKey: "VID_1A86&PID_55D3&MI_00", Instance: "7&2b4e1a2&0&0000", PortName: "COM12"},
		// Duplicate parent/interface entry for same COM12 -> deduplicated.
		{HardwareKey: "VID_1A86&PID_55D3", Instance: "5CF7133530", PortName: "COM12"},
		// Active CH343 via vendor driver with clean serial -> included, sorted before COM12.
		{HardwareKey: "VID_1A86&PID_55D3", Instance: "5CF7133868", PortName: "COM4"},
		// Non-CH343 FTDI adapter -> excluded.
		{HardwareKey: "VID_0403&PID_6001", Instance: "A50285BI", PortName: "COM5"},
		// Malformed/spoofed legacy COM1 under CH343 key -> excluded by USB device filter.
		{HardwareKey: "VID_1A86&PID_55D3", Instance: "BAD1", PortName: "COM1"},
		// Prefix collision check: PID_55D30 must not match PID_55D3.
		{HardwareKey: "VID_1A86&PID_55D30", Instance: "OTHER", PortName: "COM12"},
	}

	got := filterWindowsCH343Ports(active, enumEntries)
	if len(got) != 2 {
		t.Fatalf("got %d ports (%+v), want 2", len(got), got)
	}
	if got[0].Path != "COM4" || got[0].Serial != "5CF7133868" {
		t.Fatalf("got[0] = %+v, want COM4 / 5CF7133868", got[0])
	}
	if got[0].Label != "COM4 (Waveshare LoRa 5CF7133868)" {
		t.Fatalf("got[0].Label = %q, want COM4 (Waveshare LoRa 5CF7133868)", got[0].Label)
	}
	if got[1].Path != "COM12" || got[1].Serial != "5CF7133530" {
		t.Fatalf("got[1] = %+v, want COM12 / 5CF7133530", got[1])
	}
	if got[1].Label != "COM12 (Waveshare LoRa 5CF7133530)" {
		t.Fatalf("got[1].Label = %q, want COM12 (Waveshare LoRa 5CF7133530)", got[1].Label)
	}
	// Composite-only MI_00 entry (no parent serial) uses generic CH343 label.
	miOnly := filterWindowsCH343Ports(
		map[string]string{`\Device\USBSER000`: "COM7"},
		[]winUSBEnumPort{{HardwareKey: "VID_1A86&PID_55D3&MI_00", Instance: "7&2b4e1a2&0&0000", PortName: "COM7"}},
	)
	if len(miOnly) != 1 || miOnly[0].Label != "COM7 (Waveshare LoRa CH343)" {
		t.Fatalf("miOnly = %+v, want COM7 (Waveshare LoRa CH343)", miOnly)
	}
}

func TestFilterWindowsCH343PortsFailClosed(t *testing.T) {
	if got := filterWindowsCH343Ports(nil, []winUSBEnumPort{{HardwareKey: "VID_1A86&PID_55D3", PortName: "COM4"}}); len(got) != 0 {
		t.Fatalf("expected nil/empty when active map empty, got %+v", got)
	}
	if got := filterWindowsCH343Ports(map[string]string{`\Device\USBSER000`: "COM4"}, nil); len(got) != 0 {
		t.Fatalf("expected nil/empty when Enum\\USB empty (fail closed), got %+v", got)
	}
}
