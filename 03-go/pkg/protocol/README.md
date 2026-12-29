## 3-1. `packet.go`【共通プロトコル：36バイト固定長バイナリ】

### 概要
モーター10台 × 100Hz（秒間1,000パケット）のデータをネットワーク負荷とパース遅延を最小限に抑えて送受信するため、JSONなどのテキスト形式ではなく **36バイト固定長の独自バイナリプロトコル** を定義しているファイルです。

### 💡 設計・実装のポイント
* **JSON比で大幅なペイロード削減**：テキスト形式（JSON）では約150〜200バイトになるデータを **36バイト** に圧縮し、UDPの1パケット（MTU以内）で確実に完結させています。
* **Big Endian（ネットワークバイトオーダー）による統一**：CPUアーキテクチャの違い（x86_64 / ARMなど）によるバイト順のズレを防ぐため、`encoding/binary.BigEndian` で厳密にパッキングしています。
* **ゼロアロケーションを意識したバッファ渡し**：`Encode(buf []byte)` では関数内で新しいスライスを確保せず、呼び出し元が用意した既存バッファ（`buf`）に直接書き込む設計にすることで、高頻度送信時のGC（ガベージコレクション）負荷を抑えています。

### 📊 パケット構造（計 36 Bytes）

| オフセット | サイズ | フィールド名 | Goの型 | 格納内容・用途 |
| :--- | :--- | :--- | :--- | :--- |
| `0 〜 3` | 4 B | `DeviceID` | `uint32` | モーター識別番号（1 〜 10） |
| `4 〜 11` | 8 B | `SeqNum` | `uint64` | パケット連番（クラウド側での欠損・順序逆転検知用） |
| `12 〜 19` | 8 B | `TimestampNs` | `int64` | エッジ送信時のUnixナノ秒（E2E通信〜解析レイテンシ計測用） |
| `20 〜 23` | 4 B | `RPM` | `float32` | モーター回転数（IEEE 754 ビット変換で格納） |
| `24 〜 27` | 4 B | `Vibration` | `float32` | 振動加速度（IEEE 754 ビット変換で格納） |
| `28 〜 31` | 4 B | `Temp` | `float32` | モーター温度（℃） |
| `32 〜 35` | 4 B | `Flags` | `uint32` | 状態フラグ（0:正常, 1:ベアリング摩耗, 2:突発スパイク） |

---

### 🔍 コードブロック別解説（`./03-go/pkg/protocol/packet.go`）

処理の流れを **①〜③のブロック** に分けて解説します。

```go
package protocol

import (
	"encoding/binary"
	"errors"
	"math"
)

// =========================================================================
// ① パケットサイズ定数・センチネルエラー・データ構造体定義
// =========================================================================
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

// =========================================================================
// ② Encode：構造体 → 36バイトバイナリ変換（エッジ側で使用）
// =========================================================================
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

// =========================================================================
// ③ Decode：36バイトバイナリ → 構造体復元（クラウド側で使用）
// =========================================================================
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
```

#### ブロック別の詳細解説

* **① 定数と構造体の定義**
  * パケットサイズを `const PacketSize = 36` と定数化し、不正なサイズのパケットを弾くためのエラー `ErrInvalidPacketSize` を定義しています。
* **② `Encode`（シリアライズ処理）**
  * 渡された `buf` が36バイト以上あるかを検証したうえで、スライスの各インデックス範囲（`buf[0:4]` など）に値を直接書き込みます。
  * 浮動小数点数（`float32`）はそのままではバイト列にできないため、`math.Float32bits()` を使って **IEEE 754形式の32ビット符号なし整数（`uint32`）** にビット変換してから格納しています。
* **③ `Decode`（デシリアライズ処理）**
  * 受信バッファが厳密に `36バイト` であるか（`len(buf) != PacketSize`）をチェックし、破損パケットや関係ない通信を即座に破棄します。
  * `math.Float32frombits()` によってビット列から元の `float32` 値を復元し、ヒープ確保を抑えるため構造体を値渡し（`TelemetryPacket`）で返却します。

