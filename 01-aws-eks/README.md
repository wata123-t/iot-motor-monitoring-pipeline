# 01-aws-eks：AWS基盤（VPC / EKS / ECR）設計解説

Terraform（AWS Provider v5）を用いて、本番運用を意識したネットワーク分離と個人検証向けのコスト最適化を両立したEKS基盤を構築します。

---

## 構成リソース一覧（`main.tf`）

| ブロック | リソース / モジュール | 設計の意図・ポイント |
| :--- | :--- | :--- |
| **① プロバイダ** | `hashicorp/aws` (`ap-northeast-1`) | 低レイテンシ検証のため東京リージョンを採用 |
| **② コンテナ保管庫** | `aws_ecr_repository` (`iot-server`, `iot-simulator`) | `force_delete = true` により検証後の `destroy` でイメージごと自動削除 |
| **③ ネットワーク** | `terraform-aws-modules/vpc/aws` | 2AZ構成でPrivate Subnetにノード、Public SubnetにNLBを配置 |
| **④ K8sクラスター** | `terraform-aws-modules/eks/aws` (K8s v1.34) | `t3.medium`（2vCPU / 4GB）1台に全Podを集約しコストを最小化 |

---

## コード解説（パーマリンク引用）

### 1. コスト最適化を意識したマルチAZネットワーク設計

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/284e575c139f6f2cf0e07e38b62990c651ba7ed1/01-aws-eks/main.tf#L42-L56

> [!TIP]
> **設計のポイント**：EKSの要件を満たすため2AZ（`1a`, `1c`）を構成しつつ、`single_nat_gateway = true` を指定することでNAT Gatewayの2重課金を回避しています。

### 2. EKSクラスターとノードグループ構成

https://github.com/wata123-t/iot-motor-monitoring-pipeline/blob/284e575c139f6f2cf0e07e38b62990c651ba7ed1/01-aws-eks/main.tf#L64-L87

* **セキュリティ**：ワーカーノードはすべて `private_subnets` に配置し、インターネットからの直接アクセスを遮断しています。
* **権限自動化**：`enable_cluster_creator_admin_permissions = true` により、構築直後から `kubectl` 操作が可能です。

