package protocol

import (
	"encoding/binary"
	"errors"
	"math"
)

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ① 36バイト固定長バイナリプロトコル仕様 ＆ テレメトリ構造体定義          │
// │  ├─ PacketSize ：1パケットあたりの固定バイト数（36 Bytes）              │
// │  ├─ メモリ配置 ：[0:4]ID / [4:12]連番 / [12:20]時刻 / [20:32]センサー値  │
// │  └─ 設計意図   ：JSON比で約1/4にデータ量を圧縮しゼロアロケーション化    │
// └─────────────────────────────────────────────────────────────────────────┘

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

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ② Encode：構造体 → 36バイト Big Endian バイナリ変換（エッジ側で使用）   │
// │  ├─ [2-1] 呼び出し元が用意した既存バッファ（buf）の長さを検証           │
// │  ├─ [2-2] float32をmath.Float32bitsでIEEE754ビット列に変換して書き込み  │
// │  └─ [2-3] ヒープへの新規メモリ割り当て（アロケーション）をゼロに抑制    │
// └─────────────────────────────────────────────────────────────────────────┘
func (p *TelemetryPacket) Encode(buf []byte) error {
	// ── [2-1] 送信バッファサイズの検証 ──
	if len(buf) < PacketSize {
		return ErrInvalidPacketSize
	}

	// ── [2-2] Big Endian（ネットワークバイトオーダー）でのダイレクト書き込み ──
	binary.BigEndian.PutUint32(buf[0:4], p.DeviceID)
	binary.BigEndian.PutUint64(buf[4:12], p.SeqNum)
	binary.BigEndian.PutUint64(buf[12:20], uint64(p.TimestampNs))
	binary.BigEndian.PutUint32(buf[20:24], math.Float32bits(p.RPM))
	binary.BigEndian.PutUint32(buf[24:28], math.Float32bits(p.Vibration))
	binary.BigEndian.PutUint32(buf[28:32], math.Float32bits(p.Temp))
	binary.BigEndian.PutUint32(buf[32:36], p.Flags)
	return nil
}

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ③ Decode：36バイト Big Endian バイナリ → 構造体復元（サーバー側で使用） │
// │  ├─ [3-1] 受信パケットサイズが厳密に36バイトであるかを検証              │
// │  └─ [3-2] 固定オフセットから直接復元（リフレクション不使用で高速処理）  │
// └─────────────────────────────────────────────────────────────────────────┘
func Decode(buf []byte) (TelemetryPacket, error) {
	// ── [3-1] パケット長（36バイト厳密一致）の検証 ──
	if len(buf) != PacketSize {
		return TelemetryPacket{}, ErrInvalidPacketSize
	}

	// ── [3-2] バイトスライスからのゼロコピー構造体復元 ──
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
