# 【エッジ×AWS】工場モーター10台(仮想モデル)のUDP受信データを収集・可視化するパイプライン構築

工場の産業用モーター10台から送信される **100Hz（毎秒1,000パケット）の振動・温度・回転数データ** を、エッジ（ローカルLinux PC）からUDP通信でAWS EKSへ送信し、リアルタイム処理、異常検知、余寿命（RUL）推計、LGTM観測基盤による可視化までを一貫して行うIoTパイプラインのポートフォリオです。

> [!NOTE]
> 開発の背景や設計思想のストーリーについては、[Qiita解説記事](https://qiita.com/watapy/items/78aae139f0e601208a9b) にもまとめています。

---

## システム全体アーキテクチャ

![image.png](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/e7305230-b5ff-4288-b861-205b8f2a251c.png)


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

## クイックスタート（デプロイ手順 ＆ 動作確認）

ローカルPCでのDockerイメージビルドから、AWS EKSの構築、ワークロードの展開、エッジ側シミュレーターの起動、そして異常注入テストまでの一連の手順です。

## 1. Dockerイメージのビルド

まず、エッジ側のシミュレーター（`iot-simulator:v2`）とクラウド側の解析サーバー（`iot-server:v3`）のコンテナイメージをビルドします。

```bash
cd ./03-go/

# エッジ側シミュレーターのビルド
docker build --no-cache -f Dockerfile.simulator -t iot-simulator:v2 .

# クラウド側解析サーバーのビルド
docker build --no-cache -f Dockerfile.server -t iot-server:v3 .
```

## 2. AWSインフラの構築（Terraform 第1段階）

VPC、Amazon EKSクラスター（`iot-monitoring-cluster`）、およびECRリポジトリを構築します（完了まで約10〜15分かかります）。

```bash
cd ../01-aws-eks/terraform/
terraform init
terraform apply -auto-approve
```

## 3. kubectl接続設定 ＆ ECRへのイメージプッシュ

構築したEKSクラスターへローカルの `kubectl` を接続し、クラウド側サーバーのイメージをAmazon ECRへプッシュします。

```bash
# 1. kubectl の接続先を AWS EKS に切り替え
aws eks update-kubeconfig --region ap-northeast-1 --name iot-monitoring-cluster

# 2. ECRへログイン（<AWS_ACCOUNT_ID> はご自身の12桁のIDに置換）
aws ecr get-login-password --region ap-northeast-1 | \
  docker login --username AWS --password-stdin <AWS_ACCOUNT_ID>.dkr.ecr.ap-northeast-1.amazonaws.com

# 3. タグ付けとプッシュ（iot-server）
docker tag iot-server:v3 <AWS_ACCOUNT_ID>.dkr.ecr.ap-northeast-1.amazonaws.com/iot-server:v3
docker push <AWS_ACCOUNT_ID>.dkr.ecr.ap-northeast-1.amazonaws.com/iot-server:v3
```

> **💡 アプリ修正時の反映コマンド**
> Goのコードを変更してイメージを再プッシュした際は、以下のコマンドでPodをローリング再起動できます（`image_pull_policy = "Always"` のため最新イメージが取得されます）。
> ```bash
> kubectl rollout restart deployment/iot-server -n iot-monitoring
> ```

## 4. Kubernetesワークロード ＆ 監視基盤の展開（Terraform 第2段階）

EKS上に解析サーバー、UDP用NLB、InfluxDB v2、LGTMスタック（Prometheus / Tempo / Loki / Promtail）、およびGrafanaを一括デプロイします。

```bash
cd ../../02-k8s-workloads/terraform/
terraform init
terraform apply -auto-approve
```

デプロイ完了後、外部公開用のエンドポイント（`EXTERNAL-IP`）を確認します。

```bash
kubectl get svc -n iot-monitoring
```

*   **`iot-server-svc`（UDP :9000）**：エッジシミュレーターの送信先（NLBのDNS名）として使用
*   **`grafana-svc`（TCP :3000）**：ブラウザからダッシュボードを閲覧するURLとして使用

## 5. エッジシミュレーターの起動 ＆ Grafana確認

ローカルのLinux PC上でエッジシミュレーターのコンテナを起動し、先ほど取得した **NLBのDNS名（ポート9000）** 宛てに100HzのUDPデータ送信を開始します。

```bash
docker run --rm -p 8080:8080 \
  -e TARGET_UDP_ADDR="<iot-server-svcのEXTERNAL-IP>:9000" \
  iot-simulator:v2
```

続いて、ブラウザから以下のURLへアクセスすると、プロビジョニング済みのGrafanaダッシュボードが表示されます（初期ログインID / パスワード：`admin` / `admin`）。

```text
http://<grafana-svcのEXTERNAL-IP>:3000
```

### 🖼️ ダッシュボード表示イメージ（正常稼働時）
![正常_Motor_2.JPG](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/316f6455-7a1c-461b-996e-78caedfc030b.jpeg)

![正常_Sre_2.JPG](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/4a2d037a-ef3f-4abf-b4da-e0a899f5044e.jpeg)

## 6. 異常注入テスト（リアルタイム故障シミュレーション）

エッジシミュレーターが公開しているHTTP制御API（`:8080`）をローカルから叩き、特定のモーター（例：3号機）に擬似的な故障を発生させてクラウド側の検知挙動を確認します。

```bash
# 1. 突発スパイク（spike）を3号機に注入する（0.5秒ごとに激しい衝撃振動を発生）
curl -X POST "http://localhost:8080/api/sim/fault?device_id=3&type=spike"

# 2. ベアリング摩耗（bearing）を3号機に注入する（38Hzの高周波振動＋温度上昇）
curl -X POST "http://localhost:8080/api/sim/fault?device_id=3&type=bearing"

# 3. 正常状態に戻す（リセット）
# 3号機だけを正常に戻す場合
curl -X POST "http://localhost:8080/api/sim/reset?device_id=3"

# 1〜10号機の全台を一括で正常に戻す場合
curl -X POST "http://localhost:8080/api/sim/reset-all"

# 4. 現在の全モーターの設定状態を確認する
curl "http://localhost:8080/api/sim/status"
```

### 🖼️ 異常検知 ＆ Loki→Tempo トレース連携イメージ


![異常_Motor.JPG](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/30f2b8e6-9eea-495e-8c94-8482ca2b5b85.jpeg)

![異常_Sre.JPG](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/96cd0868-41f2-4b63-aa57-20c30b1eaec7.jpeg)


![Tempo.JPG](https://qiita-image-store.s3.ap-northeast-1.amazonaws.com/0/4239579/58d3ca15-44b3-4134-827c-b968e6889e44.jpeg)

##　7. クリーンアップ（リソースの完全削除）

検証終了後は、不要なAWS課金を防ぐためにリソースを削除します。
**必ず「K8sワークロード（NLB/LBの解放）」を先に削除してから、「AWS基盤（EKS/VPC）」を削除してください。**

```bash
# 1. 先に Kubernetes ワークロードとロードバランサー（NLB / LB）を削除
cd ./02-k8s-workloads/terraform/
terraform destroy -auto-approve

# 2. ロードバランサーの解放完了後、EKS クラスターと VPC・ECR を一括削除
cd ../../01-aws-eks/terraform/
terraform destroy -auto-approve
```

> [!IMPORTANT]
> 検証終了後は課金防止のため、必ず **`02-k8s-workloads` → `01-aws-eks` の順番** で `terraform destroy -auto-approve` を実行してください（NLB等のAWSリソース削除順序を保つため）。

