# 【エッジ×AWS】工場モーター10台(仮想モデル)のUDP受信データを収集・可視化するパイプライン構築

工場の産業用モーター10台から送信される **100Hz（毎秒1,000パケット）の振動・温度・回転数データ** を、エッジ（ローカルLinux PC）からUDP通信でAWS EKSへ送信し、リアルタイム処理、異常検知、余寿命（RUL）推計、LGTM観測基盤による可視化までを一貫して行うIoTパイプラインのポートフォリオです。

> [!NOTE]
> 開発の背景や設計思想のストーリーについては、[Qiita解説記事（準備中1）](#) にもまとめています。

---

## システム全体アーキテクチャ

![image.png](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/e7305230-b5ff-4288-b861-205b8f2a251c.png)

```mermaid
graph LR
    subgraph Edge["エッジ側（ローカル Linux PC）"]
        Sim["Go Simulator<br/>10台 × 100Hz = 1,000 pkt/s"]
    end

    subgraph AWS["クラウド側（AWS EKS / ap-northeast-1）"]
        NLB["AWS NLB<br/>(UDP :9000)"]
        Serv["Go Server<br/>10並列Worker + 異常解析"]
        Influx["InfluxDB v2<br/>時系列センサーDB"]
        LGTM["LGTM Stack<br/>Prometheus / Loki / Tempo"]
        Grafana["Grafana<br/>工場監視 & SRE画面"]
    end

    Sim -- "36B Binary / UDP" --> NLB
    NLB --> Serv
    Serv -- "10Hz 統計/RUL" --> Influx
    Serv -- "Metrics / Logs / Traces" --> LGTM
    Influx --> Grafana
    LGTM --> Grafana
```

---

## ディレクトリ構成と詳細ドキュメント

各レイヤーの設計意図やコードのブロック別解説は、ディレクトリごとの `README.md` にまとめています。

| ディレクトリ | 役割・技術スタック | 詳細ドキュメント |
| :--- | :--- | :--- |
| **`01-aws-eks/`** | **AWSインフラ基盤**（VPC / EKS v1.34 / ECR） | [01-aws-eks/README.md](./01-aws-eks/README.md) |
| **`02-k8s-workloads/`** | **K8s・監視基盤**（NLB / InfluxDB / LGTM / Grafana自動構築） | [02-k8s-workloads/README.md](./02-k8s-workloads/README.md) |
| **`03-go/`** | **エッジ・サーバーアプリ**（36Bバイナリ / `sync.Pool` / 統計異常検知） | [03-go/README.md](./03-go/README.md) |

---

## 技術的なこだわり（設計ハイライト）

* **独自36バイト固定長バイナリプロトコル**：JSON比で約1/4までデータ量を圧縮し、Big Endianによるゼロアロケーション変換を実現。
* **高スループット並列受信アーキテクチャ**：`sync.Pool` によるGC負荷抑制と、デバイス1〜10号機専用のバッファ付きChannel（10並列Worker）による処理分離。
* **AWS NLBの動的IP変動への自動追従**：エッジ側で30秒ごとに非同期DNS再解決を行い、NLBのIP切り替わり時も無停止でUDP送信を継続。
* **フルマネージドに近いIaC自動構築**：Terraform実行のみでEKS構築からGrafanaのデータソース・2種類のダッシュボードJSONの自動プロビジョニングまで完結。

---

## クイックスタート（デプロイ〜動作確認手順）

### Step 1：AWS基盤（VPC / EKS / ECR）の構築
```bash
cd 01-aws-eks
terraform init
terraform apply -auto-approve

# kubectlの接続先をEKSへ切り替え
aws eks update-kubeconfig --region ap-northeast-1 --name iot-monitoring-cluster
```

### Step 2：サーバーイメージのビルド ＆ ECRプッシュ
```bash
cd ../03-go
AWS_ACCOUNT_ID=\$(aws sts get-caller-identity --query Account --output text)
ECR_URI="\${AWS_ACCOUNT_ID}.dkr.ecr.ap-northeast-1.amazonaws.com"

aws ecr get-login-password --region ap-northeast-1 | docker login --username AWS --password-stdin \${ECR_URI}
docker build -f Dockerfile.server -t \${ECR_URI}/iot-server:v3 .
docker push \${ECR_URI}/iot-server:v3
```

### Step 3：Kubernetesワークロード・LGTM基盤の展開
```bash
cd ../02-k8s-workloads
terraform init
terraform apply -auto-approve

# 外部公開エンドポイント（NLBとGrafana）の確認
kubectl get svc -n iot-monitoring
```

### Step 4：エッジシミュレーター起動 ＆ 異常注入テスト
```bash
cd ../03-go
NLB_DNS=\$(kubectl get svc iot-server-svc -n iot-monitoring -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')

# エッジシミュレーター起動（別ターミナルで実行）
TARGET_UDP_ADDR="\${NLB_DNS}:9000" go run ./cmd/simulator/main_sim.go

# モーター3号機にベアリング摩耗異常を注入
curl -X POST "http://localhost:8080/api/sim/fault?device_id=3&type=bearing"

# 全台を正常状態へ復旧
curl -X POST "http://localhost:8080/api/sim/reset-all"
```

> [!IMPORTANT]
> 検証終了後は課金防止のため、必ず **`02-k8s-workloads` → `01-aws-eks` の順番** で `terraform destroy -auto-approve` を実行してください（NLB等のAWSリソース削除順序を保つため）。

