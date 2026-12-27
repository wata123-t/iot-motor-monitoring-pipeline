# 1. Grafana の起動を爆速化（SQLite WALモード有効＋外部アップデート確認無効）
terraform {
  required_providers {
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = "~> 2.30"
    }
  }
}

provider "kubernetes" {
  config_path    = "~/.kube/config"
}

resource "kubernetes_namespace" "iot" {
  metadata {
    name = "iot-monitoring"
  }
}

################################################################################
################################################################################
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

          # ▼ ここから追加（3つのプロビジョニングフォルダをマウント）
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






################################################################################
################################################################################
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

