# 1. クラウド解析サーバー (Deployment v3)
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
          image             = "778056636793.dkr.ecr.ap-northeast-1.amazonaws.com/iot-server:v3"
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

# 2. 解析サーバー用 Service (外部エッジからの UDP :9000 受信 + TCP :8081 API)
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

# 追加：Prometheus メトリクス収集用の内部サービス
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
