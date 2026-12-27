package protocol

import (
	"encoding/binary"
	"errors"
	"math"
)

const PacketSize = 36

var ErrInvalidPacketSize = errors.New("invalid packet size: expected 36 bytes")

// TelemetryPacket は36バイト固定長バイナリのデータ構造
type TelemetryPacket struct {
	DeviceID    uint32
	SeqNum      uint64
	TimestampNs int64
	RPM         float32
	Vibration   float32
	Temp        float32
	Flags       uint32
}

// Encode は構造体を36バイトのBig Endianバイナリに変換する（エッジ側で使用）
func (p *TelemetryPacket) Encode(buf []byte) error {
	if len(buf) < PacketSize {
		return ErrInvalidPacketSize
	}
	binary.BigEndian.PutUint32(buf[0:4], p.DeviceID)
	binary.BigEndian.PutUint64(buf[4:12], p.SeqNum)
	binary.BigEndian.PutUint64(buf[12:20], uint64(p.TimestampNs))
	binary.BigEndian.PutUint32(buf[20:24], math.Float32bits(p.RPM))
	binary.BigEndian.PutUint32(buf[24:28], math.Float32bits(p.Vibration))
	binary.BigEndian.PutUint32(buf[28:32], math.Float32bits(p.Temp))
	binary.BigEndian.PutUint32(buf[32:36], p.Flags)
	return nil
}

// Decode は36バイトのBig Endianバイナリを構造体に高速変換する（クラウド側で使用）
func Decode(buf []byte) (TelemetryPacket, error) {
	if len(buf) != PacketSize {
		return TelemetryPacket{}, ErrInvalidPacketSize
	}
	return TelemetryPacket{
		DeviceID:    binary.BigEndian.Uint32(buf[0:4]),
		SeqNum:      binary.BigEndian.Uint64(buf[4:12]),
		TimestampNs: int64(binary.BigEndian.Uint64(buf[12:20])),
		RPM:         math.Float32frombits(binary.BigEndian.Uint32(buf[20:24])),
		Vibration:   math.Float32frombits(binary.BigEndian.Uint32(buf[24:28])),
		Temp:        math.Float32frombits(binary.BigEndian.Uint32(buf[28:32])),
		Flags:       binary.BigEndian.Uint32(buf[32:36]),
	}, nil
}

