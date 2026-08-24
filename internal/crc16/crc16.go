package crc16

// Modbus computes the CRC16-MODBUS checksum (poly 0x8005, init 0xFFFF).
// It processes all input bytes and returns the resulting checksum.
func Modbus(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&0x0001 != 0 {
				crc = (crc >> 1) ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

// ModbusAppend returns data with the two CRC bytes appended in little-endian order.
func ModbusAppend(data []byte) []byte {
	crc := Modbus(data)
	out := make([]byte, 0, len(data)+2)
	out = append(out, data...)
	out = append(out, byte(crc&0xFF), byte(crc>>8))
	return out
}
