## 4-2. `otel.go`【OpenTelemetry 計装初期化】

### 概要
アプリケーションのメトリクス（Prometheus）と分散トレース（Tempo）を統一的に扱うため、**OpenTelemetry（OTel）SDK** のエクスポーターとプロバイダーを初期化するモジュールです。

### 💡 設計・実装のポイント
* **Prometheus Pull型連携**：`otel/exporters/prometheus` を `MeterProvider` に登録することで、Goアプリ自身が `/metrics` エンドポイントからメトリクスを直接公開します。
* **Tempo Push型連携（OTLP gRPC）**：分散トレースは `otlptracegrpc` を用いて、クラスター内の `tempo-svc:4317` へ非同期バッチ送信します。
* **グレースフルシャットダウン対応**：終了時にメモリ上の未送信トレースを確実に吐き出すための `Shutdown` クロージャを返却します。

### 🔍 処理ブロック別解説

* **① サービスリソースの定義（`resource.New`）**
  * テレメトリの発生源を識別するため、サービス名（`iot-backend-server`）とバージョン（`v3.0.0`）を属性として付与します。
* **② メトリクスエクスポーター設定（Prometheus）**
  * `prometheus.New()` と `metric.NewMeterProvider` を初期化し、グローバルな `MeterProvider` として登録します。
* **③ トレースエクスポーター設定（Tempo）**
  * 環境変数 `TEMPO_ENDPOINT`（デフォルト `tempo-svc:4317`）へgRPC接続するエクスポーターを生成し、`sdktrace.WithBatcher` で通信効率を高めて登録します。
