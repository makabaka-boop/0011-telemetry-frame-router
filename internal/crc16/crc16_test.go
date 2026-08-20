package crc16

import "testing"

func TestModbusKnownVectors(t *testing.T) {
	// Known CRC16-MODBUS check value for "123456789" is 0x4B37.
	got := Modbus([]byte("123456789"))
	if got != 0x4B37 {
		t.Fatalf("Modbus(123456789) = %#x, want 0x4B37", got)
	}
}

func TestModbusEmptyInput(t *testing.T) {
	// Empty input: CRC stays at initial 0xFFFF.
	if got := Modbus(nil); got != 0xFFFF {
		t.Fatalf("Modbus(empty) = %#x, want 0xFFFF", got)
	}
}

func TestModbusSingleByte(t *testing.T) {
	// Single byte 0x00 => 0x40BF (computed via the standard algorithm).
	if got := Modbus([]byte{0x00}); got != 0x40BF {
		t.Fatalf("Modbus(0x00) = %#x, want 0x40BF", got)
	}
}

func TestModbusAppend(t *testing.T) {
	payload := []byte{1, 2, 3, 4, 5}
	out := ModbusAppend(payload)
	if len(out) != len(payload)+2 {
		t.Fatalf("append length = %d, want %d", len(out), len(payload)+2)
	}
	crc := Modbus(payload)
	if out[len(out)-2] != byte(crc&0xFF) || out[len(out)-1] != byte(crc>>8) {
		t.Fatalf("appended CRC bytes wrong")
	}
}
