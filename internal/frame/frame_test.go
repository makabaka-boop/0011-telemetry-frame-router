package frame

import (
	"errors"
	"testing"

	"telemetry-frame-router/internal/crc16"
)

func TestParseValidFrame(t *testing.T) {
	raw := Build(1, "DEV00000001", 42, 1234567890123, "TEMP0001", 23.5)
	f, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse valid frame: %v", err)
	}
	if f.Version != 1 {
		t.Errorf("Version = %d, want 1", f.Version)
	}
	if f.DeviceNo != "DEV00000001" {
		t.Errorf("DeviceNo = %q", f.DeviceNo)
	}
	if f.FrameSeq != 42 {
		t.Errorf("FrameSeq = %d, want 42", f.FrameSeq)
	}
	if f.SourceTs != 1234567890123 {
		t.Errorf("SourceTs = %d", f.SourceTs)
	}
	if f.PointCode != "TEMP0001" {
		t.Errorf("PointCode = %q", f.PointCode)
	}
	if f.Value != 23.5 {
		t.Errorf("Value = %v, want 23.5", f.Value)
	}
}

func TestParseBadHeader(t *testing.T) {
	raw := Build(1, "DEV00000001", 1, 0, "TEMP0001", 1.0)
	raw[0] = 0x00
	if _, err := Parse(raw); !errors.Is(err, ErrBadHeader) {
		t.Fatalf("want ErrBadHeader, got %v", err)
	}
}

func TestParseBadLength(t *testing.T) {
	raw := Build(1, "DEV00000001", 1, 0, "TEMP0001", 1.0)
	raw[4] = 39 // declared length mismatch (40 expected)
	if _, err := Parse(raw); !errors.Is(err, ErrBadLength) {
		t.Fatalf("want ErrBadLength, got %v", err)
	}
}

func TestParseTooShort(t *testing.T) {
	if _, err := Parse([]byte{0xA5, 0x5A}); !errors.Is(err, ErrTooShort) {
		t.Fatalf("want ErrTooShort, got %v", err)
	}
}

func TestParseBadDeviceNo(t *testing.T) {
	raw := Build(1, "DEV00000001", 1, 0, "TEMP0001", 1.0)
	// corrupt device number then recompute CRC so it passes CRC stage
	copy(raw[5:17], "BADDEVICE001")
	c := crc16.Modbus(raw[2:45])
	raw[45] = byte(c & 0xFF)
	raw[46] = byte(c >> 8)
	if _, err := Parse(raw); !errors.Is(err, ErrBadDeviceNo) {
		t.Fatalf("want ErrBadDeviceNo, got %v", err)
	}
}

func TestParseCRC(t *testing.T) {
	raw := Build(1, "DEV00000001", 1, 0, "TEMP0001", 1.0)
	raw[45] ^= 0xFF // corrupt a CRC byte
	if _, err := Parse(raw); !errors.Is(err, ErrCRC) {
		t.Fatalf("want ErrCRC, got %v", err)
	}
}

func TestCheckDeviceNo(t *testing.T) {
	if !CheckDeviceNo("DEV00000001") {
		t.Error("valid device no rejected")
	}
	if CheckDeviceNo("DEV0000000X") {
		t.Error("invalid device no accepted")
	}
}
