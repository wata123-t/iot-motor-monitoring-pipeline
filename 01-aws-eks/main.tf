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

# 1. ECR リポジトリ（Dockerイメージ置き場）
resource "aws_ecr_repository" "iot_server" {
  name         = "iot-server"
  force_delete = true # terraform destroy時にイメージごと削除可能にする
}

resource "aws_ecr_repository" "iot_simulator" {
  name         = "iot-simulator"
  force_delete = true
}

# 2. VPC（ネットワーク）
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

# 3. EKS クラスター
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

output "ecr_server_url" {
  value = aws_ecr_repository.iot_server.repository_url
}

output "ecr_simulator_url" {
  value = aws_ecr_repository.iot_simulator.repository_url
}

