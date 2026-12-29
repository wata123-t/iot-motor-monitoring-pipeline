# 02-k8s-workloads：Kubernetes・LGTM観測基盤 設計解説

Kubernetes / AWS Providerを用い、UDP受信サービス・時系列DB（InfluxDB）・LGTMスタック（Prometheus / Loki / Tempo / Grafana）をすべてコード（IaC）として展開します。

---

## ファイル構成と役割

| ファイル名 | 役割 | 主な技術要素 |
| :--- | :--- | :--- |
| **`main.tf`** | ネームスペース定義 ＆ Grafana構築 | SQLite WALモード有効化による高速起動・リソース制限 |
| **`iot-apps.tf`** | Go解析サーバー ＆ 通信窓口分離 | 外部公開用 **AWS NLB (UDP :9000)** と内部限定 **ClusterIP (:8081)** |
| **`influxdb.tf`** | 時系列データベース（InfluxDB v2） | 環境変数によるOrg / Bucket / Tokenの自動初期セットアップ |
| **`monitoring.tf`** | LGTM観測基盤（Metrics / Trace / Log） | Prometheus (5s間隔) / Tempo (OTLP gRPC) / Loki + Promtail |
| **`grafana-provisioning.tf`** | ダッシュボード完全自動プロビジョニング | ConfigMap経由でデータソースと2種類のJSON画面を自動登録 |

---

## コード解説（パーマリンク引用）

### 1. 外部公開（UDP）と内部監視（TCP）の通信窓口分離（`iot-apps.tf`）

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/2a5f2fdb48eb4b932535b7cfa99e1c6df0b830d3/02-k8s-workloads/iot-apps.tf#L53-L80

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/2a5f2fdb48eb4b932535b7cfa99e1c6df0b830d3/02-k8s-workloads/iot-apps.tf#L81-L103

> [!IMPORTANT]
> **セキュリティ設計**：外部エッジからはデータ送信用の **UDP :9000（NLB）** のみを受け付け、メトリクスやサマリーAPI（TCP :8081）は `ClusterIP` としてクラスター内部に隔離しています。

### 2. Grafanaの爆速起動とゼロタッチ・プロビジョニング（`main.tf` / `grafana-provisioning.tf`）

[※ここに `02-k8s-workloads/grafana-provisioning.tf` のパーマリンク（1行）を貼る
](https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/2a5f2fdb48eb4b932535b7cfa99e1c6df0b830d3/02-k8s-workloads/iot-apps.tf#L81-L103)

* `GF_DATABASE_WAL=true` とアップデート確認無効化により、Pod起動直後から即座にダッシュボードが利用可能です。
* `dashboards/factory-dashboard.json`（現場保全向け）と `dashboards/sre-dashboard.json`（システム健全性向け）を起動時に自動ロードします。

