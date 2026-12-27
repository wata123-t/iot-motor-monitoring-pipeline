# InfluxDB v2 Deployment (ローカル検証用の軽量構成)
resource "kubernetes_deployment" "influxdb" {
  metadata {
    name      = "influxdb"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = {
        app = "influxdb"
      }
    }
    template {
      metadata {
        labels = {
          app = "influxdb"
        }
      }
      spec {
        container {
          name  = "influxdb"
          image = "influxdb:2.7-alpine"
          port {
            container_port = 8086
          }
          # 自動初期セットアップ設定（起動と同時にOrg/Bucket/Tokenを自動生成）
          env {
            name  = "DOCKER_INFLUXDB_INIT_MODE"
            value = "setup"
          }
          env {
            name  = "DOCKER_INFLUXDB_INIT_USERNAME"
            value = "admin"
          }
          env {
            name  = "DOCKER_INFLUXDB_INIT_PASSWORD"
            value = "adminpassword"
          }
          env {
            name  = "DOCKER_INFLUXDB_INIT_ORG"
            value = "iot-org"
          }
          env {
            name  = "DOCKER_INFLUXDB_INIT_BUCKET"
            value = "motor-metrics"
          }
          env {
            name  = "DOCKER_INFLUXDB_INIT_ADMIN_TOKEN"
            value = "my-super-secret-auth-token"
          }
          # メモリ使いすぎ防止（最大512MB）
          resources {
            limits = {
              memory = "512Mi"
              cpu    = "500m"
            }
            requests = {
              memory = "256Mi"
              cpu    = "100m"
            }
          }
        }
      }
    }
  }
}

# InfluxDB Service (クラスター内部通信用 ClusterIP)
resource "kubernetes_service" "influxdb" {
  metadata {
    name      = "influxdb-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    selector = {
      app = "influxdb"
    }
    type = "ClusterIP"
    port {
      port        = 8086
      target_port = 8086
    }
  }
}

