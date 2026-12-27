# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ① InfluxDB v2 Deployment（時系列センサーデータベース）                  │
# │  ├─ 軽量イメージ ：influxdb:2.7-alpine を採用し起動時間と容量を削減     │
# │  ├─ 自動初期化   ：INIT_MODE = setup により起動時にOrg/Bucketを自動生成 │
# │  └─ リソース制限 ：memory 512Mi 上限設定でt3.medium内のOOMKillを防止    │
# └─────────────────────────────────────────────────────────────────────────┘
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
          # ── 自動初期セットアップ設定（起動と同時にOrg/Bucket/Tokenを自動生成） ──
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
          # ── メモリ使いすぎ防止（最大512MB） ──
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

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ② InfluxDB Service（クラスター内部通信用 ClusterIP / TCP :8086）        │
# │  └─ 設計意図 ：Go解析サーバーからの書き込みとGrafanaからのFluxクエリを │
# │                 クラスター内部ネットワーク（influxdb-svc）に限定         │
# └─────────────────────────────────────────────────────────────────────────┘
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
