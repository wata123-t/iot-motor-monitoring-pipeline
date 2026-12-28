# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ① Kubernetes & AWS プロバイダ ＆ 専用ネームスペース（iot-monitoring）   │
# │  ├─ 接続先設定 ：ローカルの ~/.kube/config（aws eks update-kubeconfig） │
# │  └─ 論理分離   ：全ワークロードを iot-monitoring 名前空間へ集約         │
# └─────────────────────────────────────────────────────────────────────────┘
terraform {
  required_providers {
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = "~> 2.30"
    }
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "kubernetes" {
  config_path = "~/.kube/config"
}

provider "aws" {
  region = "ap-northeast-1"
}

resource "kubernetes_namespace" "iot" {
  metadata {
    name = "iot-monitoring"
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ② Grafana Deployment（可視化ダッシュボード基盤）                        │
# │  ├─ 起動高速化 ：SQLite WALモード有効化 ＆ 外部アップデート確認の無効化 │
# │  ├─ リソース   ：requests(128Mi) / limits(256Mi) でメモリ枯渇を防止     │
# │  └─ 自動構築   ：ConfigMap経由でデータソース・ダッシュボードを自動注入  │
# └─────────────────────────────────────────────────────────────────────────┘
resource "kubernetes_deployment" "grafana" {
  metadata {
    name      = "grafana"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = {
        app = "grafana"
      }
    }

    template {
      metadata {
        labels = {
          app = "grafana"
        }
      }
      spec {
        container {
          name  = "grafana"
          image = "grafana/grafana:11.3.0"
          port {
            container_port = 3000
          }
          env {
            name  = "GF_SECURITY_ADMIN_USER"
            value = "admin"
          }
          env {
            name  = "GF_SECURITY_ADMIN_PASSWORD"
            value = "admin"
          }
          # ── 起動高速化＆オフライン安定化オプション ──
          env {
            name  = "GF_DATABASE_WAL"
            value = "true"
          }
          env {
            name  = "GF_ANALYTICS_CHECK_FOR_UPDATES"
            value = "false"
          }
          env {
            name  = "GF_PLUGINS_PUBLIC_KEY_RETRIEVAL_DISABLED"
            value = "true"
          }
          resources {
            requests = {
              memory = "128Mi"
              cpu    = "50m"
            }
            limits = {
              memory = "256Mi"
              cpu    = "250m"
            }
          }

          # ── プロビジョニング用ConfigMapの3フォルダマウント ──
          volume_mount {
            name       = "datasources"
            mount_path = "/etc/grafana/provisioning/datasources"
          }
          volume_mount {
            name       = "dashboard-provider"
            mount_path = "/etc/grafana/provisioning/dashboards"
          }
          volume_mount {
            name       = "dashboards-json"
            mount_path = "/var/lib/grafana/dashboards"
          }
        }

        volume {
          name = "datasources"
          config_map {
            name = kubernetes_config_map.grafana_datasources.metadata[0].name
          }
        }

        volume {
          name = "dashboard-provider"
          config_map {
            name = kubernetes_config_map.grafana_dashboard_provider.metadata[0].name
          }
        }

        volume {
          name = "dashboards-json"
          config_map {
            name = kubernetes_config_map.grafana_dashboards_json.metadata[0].name
          }
        }
      }
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ③ Grafana Service（AWS CLB/NLB 経由のブラウザ公開窓口）                 │
# │  └─ type = LoadBalancer により外部ブラウザから :3000 で直接アクセス可能 │
# └─────────────────────────────────────────────────────────────────────────┘
resource "kubernetes_service" "grafana" {
  metadata {
    name      = "grafana-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    selector = {
      app = "grafana"
    }
    type = "LoadBalancer" # ← NodePort から変更
    port {
      port        = 3000
      target_port = 3000
      # ← node_port = 30300 は削除
    }
  }
}
