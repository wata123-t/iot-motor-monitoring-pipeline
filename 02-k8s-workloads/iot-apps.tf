# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ① クラウド解析サーバー Deployment（iot-server:v3）                      │
# │  ├─ イメージ取得 ：ECRから最新イメージ（v3）を常にPull（Always）         │
# │  ├─ 公開ポート   ：UDP :9000（テレメトリ受信）/ TCP :8081（メトリクス） │
# │  └─ リソース制限 ：memory 256Mi / cpu 500m（t3.medium内での安定稼働）   │
# └─────────────────────────────────────────────────────────────────────────┘

data "aws_caller_identity" "current" {}

resource "kubernetes_deployment" "iot_server" {
  metadata {
    name      = "iot-server"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = {
        app = "iot-server"
      }
    }
    template {
      metadata {
        labels = {
          app = "iot-server"
        }
      }
      spec {
        container {
          name              = "iot-server"
          image             = "${data.aws_caller_identity.current.account_id}.dkr.ecr.ap-northeast-1.amazonaws.com/iot-server:v3"
          image_pull_policy = "Always"
          port {
            container_port = 9000
            protocol       = "UDP"
          }
          port {
            container_port = 8081
            protocol       = "TCP"
          }
          resources {
            limits = {
              memory = "256Mi"
              cpu    = "500m"
            }
          }
        }
      }
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ② 外部エッジ受信用 Service（AWS Network Load Balancer / UDP :9000）     │
# │  ├─ NLB指定      ：アノテーションでUDP通信対応のNLBを自動プロビジョニング │
# │  └─ セキュリティ ：外部へはデータ受信用のUDP :9000のみを公開            │
# └─────────────────────────────────────────────────────────────────────────┘
resource "kubernetes_service" "iot_server" {
  metadata {
    name      = "iot-server-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
    annotations = {
      # UDP通信を受け付けるため Network Load Balancer (NLB) を指定
      "service.beta.kubernetes.io/aws-load-balancer-type" = "nlb"
    }
  }
  spec {
    selector = {
      app = "iot-server"
    }
    type = "LoadBalancer"
    port {
      name        = "udp-ingest"
      port        = 9000
      target_port = 9000
      protocol    = "UDP"
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ③ Prometheus メトリクス収集用 内部Service（ClusterIP / TCP :8081）      │
# │  └─ 設計意図 ：監視用API（/metrics, /api/summary）をクラスター内限定に  │
# │                 隔離し、インターネットからの不正アクセスを遮断          │
# └─────────────────────────────────────────────────────────────────────────┘
resource "kubernetes_service" "iot_server_metrics" {
  metadata {
    name      = "iot-server-metrics-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    selector = {
      app = "iot-server"
    }
    type = "ClusterIP"
    port {
      name        = "metrics"
      port        = 8081
      target_port = 8081
      protocol    = "TCP"
    }
  }
}
