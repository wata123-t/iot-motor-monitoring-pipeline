# 03-go：エッジシミュレーター ＆ 高速UDP解析サーバー 設計解説

Go言語の標準ライブラリとGoroutine/Channelを活かし、**毎秒1,000パケット（10台 × 100Hz）の低遅延処理・異常検知・OpenTelemetry計装** を実装しています。

---

## パッケージ構成

```text
03-go/
├── cmd/
│   ├── simulator/main_sim.go   # エッジ側：10台モーター模擬・36BバイナリUDP送信・異常注入API
│   └── server/main_serv.go     # クラウド側：sync.Pool高速受信・10並列Worker・DB/OTel連携
├── internal/
│   ├── analyzer/analyzer.go    # 統計異常検知エンジン（RMS・尖度・高周波エネルギー・RUL推計）
│   └── telemetry/otel.go       # OpenTelemetry初期化（Prometheus & Tempo OTLPエクスポーター）
└── pkg/
    └── protocol/packet.go      # 36バイト固定長バイナリのBig Endianエンコード/デコード
```

## パッケージ構成と詳細ドキュメント

各モジュールの処理フローやブロック別の詳細解説は、ソースコードと同階層の `README.md` にまとめています。

| パッケージ / ファイル | 役割・主な技術要素 | 詳細ドキュメント |
| :--- | :--- | :--- |
| **`pkg/protocol/packet.go`** | **共通バイナリプロトコル**（36B固定長 / Big Endian / ゼロアロケーション） | [pkg/protocol/README.md](./pkg/protocol/README.md) |
| **`cmd/simulator/main_sim.go`** | **エッジシミュレーター**（100Hz並行送信 / NLB動的DNS追従 / 異常注入API） | [cmd/simulator/README.md](./cmd/simulator/README.md) |
| **`cmd/server/main_serv.go`** | **クラウド解析サーバー**（`sync.Pool` / 10並列Worker / OTel計装 / InfluxDB） | [cmd/server/README.md](./cmd/server/README.md) |
| **`internal/analyzer/analyzer.go`** | **統計異常検知エンジン**（RMS / 尖度 / 高周波エネルギー / RUL推計） | [internal/analyzer/README.md](./internal/analyzer/README.md) |
| **`internal/telemetry/otel.go`** | **OpenTelemetry計装**（Prometheus `/metrics` ＆ Tempo OTLP gRPC連携） | [internal/telemetry/README.md](./internal/telemetry/README.md) |

---

## コア実装の解説（パーマリンク引用）

### 1. 36バイト固定長バイナリプロトコル（`pkg/protocol/packet.go`）
https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/d78c3bed9712d6208ddb1165c973c0a8b3c0beac/03-go/pkg/protocol/packet.go#L59-L75

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/d78c3bed9712d6208ddb1165c973c0a8b3c0beac/03-go/pkg/protocol/packet.go#L37-L52

* **メモリレイアウト**：`[0:4]DeviceID` / `[4:12]SeqNum` / `[12:20]TimestampNs` / `[20:24]RPM` / `[24:28]Vibration` / `[28:32]Temp` / `[32:36]Flags`
* **設計意図**：JSONテキストではなく固定長バイナリで送受信することで、ネットワーク帯域を約1/4に削減し、リフレクションなしの高速デコードを実現しています。

### 2. AWS NLBのIP変動に追従する動的DNS解決（`cmd/simulator/main_sim.go`）

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/3647b43b79fe477d14d0368649ffbe19c8527e81/03-go/cmd/simulator/main_sim.go#L70-L117

> [!TIP]
> **実運用を見据えた工夫**：`net.DialUDP` で接続先を固定すると、AWS NLBのIPが切り替わった際にパケットが到達しなくなります。本実装では非接続ソケット（`ListenUDP`）と30秒ごとの非同期DNS再解決を組み合わせ、無停止で追従します。

### 3. ゼロアロケーション受信と10並列Worker振り分け（`cmd/server/main_serv.go`）

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/3647b43b79fe477d14d0368649ffbe19c8527e81/03-go/cmd/server/main_serv.go#L200-L269

* **`sync.Pool` によるGC抑制**：36バイトの受信スライスを使い回すことで、毎秒1,000回の受信でもヒープ割り当てを最小限に抑えています。
* **非ブロッキング振り分け**：`select` + `default` により、万が一特定デバイスのキューが満杯になっても受信スレッド全体を止めず、ドロップ数をメトリクスへ計上します。
* **スマートサンプリング**：全パケットでトレースを生成すると負荷が高いため、`SeqNum % 100 == 0`（1%）のタイミングでTempo分散トレースを開始します。

### 4. リアルタイム統計異常検知と余寿命（RUL）推計（`internal/analyzer/analyzer.go`）

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/3647b43b79fe477d14d0368649ffbe19c8527e81/03-go/internal/analyzer/analyzer.go#L32-L99

* 直近256サンプル（2.56秒分）の振動波形から **実効値（RMS）・尖度（Kurtosis）・高周波エネルギー（隣接差分）** を1パスで算出し、温度と組み合わせて異常スコア（0.0〜1.0）と余寿命（RUL）を推計します。

