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

## 5-2. Kubernetesワークロード層（`02-k8s-workloads/terraform/`）

EKSクラスター（またはローカル検証用の `kind`）に対し、`hashicorp/kubernetes` プロバイダーを用いてすべてのK8sリソースを展開するディレクトリです。


### 5-2-1. `iot-apps.tf`【解析サーバー ＆ UDP用 AWS NLB】

#### 💡 設計・実装のポイント
* **UDP通信を受け付けるAWS NLBの自動プロビジョニング**：一般的なALB（HTTP/HTTPS専用）ではUDPを扱えないため、Serviceのアノテーションに `"service.beta.kubernetes.io/aws-load-balancer-type" = "nlb"` を指定し、ポート `9000/UDP` を受け付けるNetwork Load Balancerを自動生成しています。
* **外部公開ポートと内部監視ポートの分離**：外部エッジ向けには `LoadBalancer`（UDP :9000）を公開し、Prometheusがメトリクスを収集する `/metrics`（TCP :8081）はクラスター内部限定の `ClusterIP` に分離してセキュリティを保っています。

#### 🖼️ コード図解（`./02-k8s-workloads/terraform/iot-apps.tf`）
> ※ここに `iot-apps.tf` のコードブロック図解画像を貼り付けます。
> `![iot-apps.tfコード図解](画像URLをここに挿入)`

#### 🔍 処理ブロック別解説
* **① `kubernetes_deployment.iot_server`**：ECR上の最新イメージ（`v3`）を指定し、UDP `:9000` と TCP `:8081` を開放した解析サーバーPodをデプロイします（メモリ上限 `256Mi` / CPU `500m`）。
* **② `kubernetes_service.iot_server`**：外部エッジからのUDPパケットをPodへルーティングするNLBを作成します。
* **③ `kubernetes_service.iot_server_metrics`**：Prometheusから `iot-server-metrics-svc:8081` でスクレイピングするための内部エンドポイントです。

---

### 5-2-2. `influxdb.tf`【時系列データベース InfluxDB v2】

#### 💡 設計・実装のポイント
* **完全ゼロタッチの初期セットアップ**：環境変数 `DOCKER_INFLUXDB_INIT_MODE = "setup"` を指定することで、コンテナ起動と同時に組織（`iot-org`）・バケット（`motor-metrics`）・認証トークンを自動生成し、手動の初期設定画面操作を不要にしています。
* **リソース制限によるノード保護**：高頻度書き込みによるメモリ枯渇を防ぐため、リソース上限を `512Mi` / `500m` に制限しています。

#### 🔍 処理ブロック別解説
* **① `kubernetes_deployment.influxdb`**：`influxdb:2.7-alpine` イメージを使用し、初期セットアップ用環境変数を注入して起動します。
* **② `kubernetes_service.influxdb`**：解析サーバーやGrafanaから `influxdb-svc:8086` でアクセスできるよう `ClusterIP` を割り当てます。

---

### 5-2-3. `monitoring.tf`【LGTM オブザーバビリティ基盤】

#### 💡 設計・実装のポイント
* **全コンポーネントの軽量チューニング**：1台の `t3.medium` ノード上で無理なく共存できるよう、Prometheus・Tempo・Lokiのメモリ上限を各 `256Mi`、Promtailを `128Mi` に抑えたマイクロ構成にしています。
* **Promtailによるコンテナログ自動収集**：ワーカーノードの `/var/log/pods` を `host_path` で読み取り専用マウントし、`iot-monitoring` 名前空間内の解析サーバーが出力するJSON標準出力ログを自動的にLokiへ転送します。

#### 🔍 処理ブロック別解説
* **① Prometheus（メトリクス収集）**：5秒間隔（`scrape_interval: 5s`）で解析サーバーの `:8081/metrics` を収集し、直近2時間分のメトリクスを保持します。
* **② Tempo（分散トレーシング）**：OTLP gRPC（ポート `4317`）でGoサーバーからトレースを受け取り、ローカルストレージにブロック保存します。
* **③ Loki ＆ Promtail（構造化ログ集約）**：PromtailがCRI形式のPodログをパースしてLoki（ポート `3100`）へプッシュします。

---

### 5-2-4. `main_2.tf` / `grafana-provisioning.tf` / `datasources.yaml`【Grafana 自動構築】

#### 💡 設計・実装のポイント
* **Grafanaの高速起動チューニング**：環境変数でSQLiteのWALモード有効化（`GF_DATABASE_WAL=true`）や外部アップデート確認の無効化を設定し、Pod起動時間を大幅に短縮しています。
* **ログイン即監視できる完全プロビジョニング**：`datasources.yaml` と2種類のダッシュボードJSON（`factory-dashboard.json`, `sre-dashboard.json`）を `kubernetes_config_map` に格納してコンテナ内の規定ディレクトリへマウントすることで、デプロイ直後からすべてのグラフが描画された状態になります。
* **Loki → Tempo のワンクリック相関リンク**：`datasources.yaml` の Loki 設定内に `derivedFields`（正規表現 `"trace_id":"(\w+)"`）を定義しているため、異常検知ログの `trace_id` をクリックするだけで該当リクエストの分散トレース画面へ直接ジャンプできます。

#### 🖼️ コード図解（`./02-k8s-workloads/terraform/grafana-provisioning.tf`）
> ※ここに `grafana-provisioning.tf` のコードブロック図解画像を貼り付けます。
> `![grafana-provisioning.tfコード図解](画像URLをここに挿入)`

#### 🔍 処理ブロック別解説
* **① `main_2.tf`**：`iot-monitoring` Namespaceの作成、Grafana Deployment（`grafana/grafana:11.3.0`）、およびブラウザからアクセスするための `LoadBalancer` Service（ポート `3000`）を定義しています。
* **② `grafana-provisioning.tf`**：データソース定義ファイル、ダッシュボードプロバイダー設定、および2つのダッシュボードJSONをそれぞれConfigMapとしてKubernetesに登録します。
* **③ `dashboards/*.json`**：
  * **`factory-dashboard.json`（工場設備監視）**：モーター10台の最新RPMゲージ、稼働ステータス一覧（`●正常` / `▲警告` / `×異常`）、E2Eレイテンシ（µs）、およびドロップダウン変数（`${device_id}`）で切り替えられる個別モーターの振動波形・温度・異常スコアを表示します。
  * **`sre-dashboard.json`（システムSRE監視）**：秒間受信スループット（`packets/sec`）、解析レイテンシ（`p95 / p99`）、Goのヒープメモリ使用量、およびLokiの異常検知ログテーブルを表示します。



