# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ① Terraform ＆ AWS プロバイダ基本設定                                   │
# │  ├─ 使用プロバイダ ：hashicorp/aws (~> 5.0)                             │
# │  └─ リージョン     ：ap-northeast-1（東京リージョン）                   │
# └─────────────────────────────────────────────────────────────────────────┘
terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region = "ap-northeast-1"
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ② ECR コンテナレジストリ（Dockerイメージ保管庫）                        │
# │  ├─ iot_server    ：クラウド側UDP受信・異常検知サーバー用イメージ       │
# │  ├─ iot_simulator ：エッジ側10台モーターシミュレーター用イメージ        │
# │  └─ 設計意図      ：force_delete = true で検証後の環境破棄を自動化      │
# └─────────────────────────────────────────────────────────────────────────┘
resource "aws_ecr_repository" "iot_server" {
  name         = "iot-server"
  force_delete = true # terraform destroy時にイメージごと削除可能にする
}

resource "aws_ecr_repository" "iot_simulator" {
  name         = "iot-simulator"
  force_delete = true
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ③ VPC ネットワーク基盤（マルチAZ構成 ＆ コスト最適化）                  │
# │  ├─ CIDR / AZ     ：10.0.0.0/16 を2AZ（1a, 1c）のPublic/Privateへ分割   │
# │  ├─ Private Subnet：EKSワーカーノードを配置し外部からの直接通信を遮断   │
# │  ├─ Public Subnet ：インターネット公開用NLB（UDP受信窓口）を配置        │
# │  └─ コスト最適化  ：single_nat_gateway = true でNAT課金を最小限に抑制   │
# └─────────────────────────────────────────────────────────────────────────┘
module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "~> 5.0"

  name = "iot-eks-vpc"
  cidr = "10.0.0.0/16"

  azs             = ["ap-northeast-1a", "ap-northeast-1c"]
  private_subnets = ["10.0.1.0/24", "10.0.2.0/24"]
  public_subnets  = ["10.0.101.0/24", "10.0.102.0/24"]

  enable_nat_gateway   = true
  single_nat_gateway   = true # コスト節約のためNATゲートウェイは1つに集約
  enable_dns_hostnames = true
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ④ Amazon EKS クラスター ＆ マネージドノードグループ                     │
# │  ├─ クラスター設定：Kubernetes v1.34 / Private Subnet上にノード配置     │
# │  ├─ 権限管理      ：作成者（実行IAM）へクラスター管理者権限を自動付与   │
# │  └─ ノードスペック：t3.medium（2vCPU / 4GB RAM）で全Podを1台へ集約稼働  │
# └─────────────────────────────────────────────────────────────────────────┘
module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 20.0"

  cluster_name    = "iot-monitoring-cluster"
  cluster_version = "1.34"

  vpc_id                         = module.vpc.vpc_id
  subnet_ids                     = module.vpc.private_subnets
  cluster_endpoint_public_access = true

  # 実行ユーザーにクラスター管理者権限を自動付与
  enable_cluster_creator_admin_permissions = true

  eks_managed_node_groups = {
    default = {
      ami_type       = "AL2023_x86_64_STANDARD"
      instance_types = ["t3.medium"] # 全Pod収容のため4GBメモリを確保
      min_size       = 1
      max_size       = 2
      desired_size   = 1
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ⑤ アウトプット定義（コンテナビルド・Pushスクリプト参照用）              │
# │  └─ 生成されたECRリポジトリのURLを標準出力・ステートへ出力              │
# └─────────────────────────────────────────────────────────────────────────┘
output "ecr_server_url" {
  value = aws_ecr_repository.iot_server.repository_url
}

output "ecr_simulator_url" {
  value = aws_ecr_repository.iot_simulator.repository_url
}
