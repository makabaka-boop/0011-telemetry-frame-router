package frame

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"telemetry-frame-router/internal/crc16"
)

const (
	HeaderHigh = 0xA5
	HeaderLow  = 0x5A
	// Expected length after the length field, up to (excluding) CRC.
	ExpectedLength = 40
	// TotalFrameLen is the complete frame size in bytes.
	TotalFrameLen = 47
	DeviceNoLen   = 12
)

var deviceNoRe = regexp.MustCompile(`^DEV[0-9]{8}$`)

var (
	ErrBadHeader   = errors.New("invalid frame header")
	ErrBadLength   = errors.New("invalid frame length")
	ErrBadDeviceNo = errors.New("invalid device number format")
	ErrCRC         = errors.New("crc16 mismatch")
	ErrTooShort    = errors.New("frame too short")
)

// Frame is a parsed telemetry frame.
type Frame struct {
	Version   byte
	DeviceNo  string
	FrameSeq  uint32
	SourceTs  int64
	PointCode string
	Value     float64
}

// Parse decodes a complete binary frame, validating header, length,
// device number format and CRC16. It returns the parsed fields on success.
func Parse(raw []byte) (*Frame, error) {
	if err := validateEnvelope(raw); err != nil {
		return nil, err
	}

	deviceNo := decodeDeviceNo(raw)
	if !deviceNoRe.MatchString(deviceNo) {
		return nil, ErrBadDeviceNo
	}

	return decodeFrame(raw, deviceNo), nil
}

// validateEnvelope checks the fixed-size portions of a frame before any
// variable fields are decoded.
func validateEnvelope(raw []byte) error {
	if len(raw) < TotalFrameLen {
		return ErrTooShort
	}
	if !CheckHeader(raw) {
		return ErrBadHeader
	}
	if declaredLength(raw) != ExpectedLength {
		return ErrBadLength
	}
	if len(raw) != TotalFrameLen {
		return ErrBadLength
	}

	// CRC covers from version byte through value field (offset 2..44).
	if !verifyCRC(raw[2:45], raw[45], raw[46]) {
		return ErrCRC
	}
	return nil
}

func declaredLength(raw []byte) int {
	return int(binary.BigEndian.Uint16(raw[3:5]))
}

func decodeDeviceNo(raw []byte) string {
	return strings.TrimRight(string(raw[5:17]), "\x00 ")
}

func decodeFrame(raw []byte, deviceNo string) *Frame {
	frame := &Frame{
		Version:   raw[2],
		DeviceNo:  deviceNo,
		FrameSeq:  binary.BigEndian.Uint32(raw[17:21]),
		SourceTs:  int64(binary.BigEndian.Uint64(raw[21:29])),
		PointCode: string(raw[29:37]),
	}
	frame.Value = math.Float64frombits(binary.BigEndian.Uint64(raw[37:45]))
	return frame
}

func verifyCRC(data []byte, lo, hi byte) bool {
	crc := crc16.Modbus(data)
	actual := uint16(hi)<<8 | uint16(lo)
	return crc == actual
}

// CheckHeader reports whether raw begins with the valid frame header.
func CheckHeader(raw []byte) bool {
	return len(raw) >= 2 && raw[0] == HeaderHigh && raw[1] == HeaderLow
}

// CheckDeviceNo validates the device number format.
func CheckDeviceNo(no string) bool {
	return deviceNoRe.MatchString(no)
}

// Build assembles a complete frame from fields, computing the CRC.
func Build(version byte, deviceNo string, seq uint32, ts int64, pointCode string, value float64) []byte {
	out := make([]byte, TotalFrameLen)
	out[0] = HeaderHigh
	out[1] = HeaderLow
	out[2] = version
	binary.BigEndian.PutUint16(out[3:5], ExpectedLength)
	// Pad device number to a full 12-byte ASCII field with spaces.
	for i := 5; i < 17; i++ {
		out[i] = ' '
	}
	copy(out[5:17], deviceNo)
	binary.BigEndian.PutUint32(out[17:21], seq)
	binary.BigEndian.PutUint64(out[21:29], uint64(ts))
	copy(out[29:37], pointCode)
	binary.BigEndian.PutUint64(out[37:45], math.Float64bits(value))
	crc := crc16.Modbus(out[2:45])
	out[45] = byte(crc & 0xFF)
	out[46] = byte(crc >> 8)
	return out
}

// FormatError returns a short human-readable string for a parse error.
func FormatError(err error) string {
	switch err {
	case ErrBadHeader:
		return "invalid frame header"
	case ErrBadLength:
		return "invalid frame length"
	case ErrBadDeviceNo:
		return "invalid device number format"
	case ErrCRC:
		return "crc16 mismatch"
	case ErrTooShort:
		return "frame too short"
	default:
		return fmt.Sprintf("frame error: %v", err)
	}
}
