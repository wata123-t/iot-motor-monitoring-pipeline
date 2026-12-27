# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ① Prometheus（メトリクス収集・時系列保存）                              │
# │  ├─ 収集対象   ：iot-server-metrics-svc:8081 (/metrics) を5秒間隔で取得 │
# │  ├─ リソース   ：t3.medium(4GB)収容のため、メモリ上限256Mi・保持2h制限   │
# │  └─ 内部公開   ：ClusterIP (prometheus-svc:9090) でGrafanaへ提供        │
# └─────────────────────────────────────────────────────────────────────────┘

# ── [1-1] Prometheus スクレイプ設定（5秒間隔でGoサーバーからメトリクス取得） ──
resource "kubernetes_config_map" "prometheus_config" {
  metadata {
    name      = "prometheus-config"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  data = {
    "prometheus.yml" = <<-EOT
      global:
        scrape_interval: 5s
      scrape_configs:
        - job_name: 'iot-backend'
          static_configs:
            - targets: ['iot-server-metrics-svc:8081']
    EOT
  }
}

# ── [1-2] Prometheus Deployment ──
resource "kubernetes_deployment" "prometheus" {
  metadata {
    name      = "prometheus"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = { app = "prometheus" }
    }
    template {
      metadata {
        labels = { app = "prometheus" }
      }
      spec {
        container {
          name  = "prometheus"
          image = "prom/prometheus:v2.55.1"
          args  = ["--config.file=/etc/prometheus/prometheus.yml", "--storage.tsdb.retention.time=2h"]
          port { container_port = 9090 }
          volume_mount {
            name       = "config-volume"
            mount_path = "/etc/prometheus"
          }
          resources {
            limits = { memory = "256Mi", cpu = "250m" }
          }
        }
        volume {
          name = "config-volume"
          config_map { name = kubernetes_config_map.prometheus_config.metadata[0].name }
        }
      }
    }
  }
}

# ── [1-3] Prometheus Service（Grafanaデータソース参照用） ──
resource "kubernetes_service" "prometheus" {
  metadata {
    name      = "prometheus-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    selector = { app = "prometheus" }
    port {
      port        = 9090
      target_port = 9090
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ② Tempo（OpenTelemetry 分散トレーシング基盤）                           │
# │  ├─ 受信窓口   ：OTLP gRPC (:4317) でGoサーバーからトレーススパンを受信 │
# │  ├─ ストレージ ：検証用途のためローカル一時領域（/tmp/tempo/blocks）へ  │
# │  └─ 内部公開   ：HTTP検索(:3200) / OTLP受信(:4317) をtempo-svcで公開    │
# └─────────────────────────────────────────────────────────────────────────┘

# ── [2-1] Tempo 設定ファイル（OTLP gRPC受信＆ローカルストレージ） ──
resource "kubernetes_config_map" "tempo_config" {
  metadata {
    name      = "tempo-config"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  data = {
    "tempo.yaml" = <<-EOT
      server:
        http_listen_port: 3200
      distributor:
        receivers:
          otlp:
            protocols:
              grpc:
                endpoint: 0.0.0.0:4317
      storage:
        trace:
          backend: local
          local:
            path: /tmp/tempo/blocks
    EOT
  }
}

# ── [2-2] Tempo Deployment ──
resource "kubernetes_deployment" "tempo" {
  metadata {
    name      = "tempo"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = { app = "tempo" }
    }
    template {
      metadata {
        labels = { app = "tempo" }
      }
      spec {
        container {
          name  = "tempo"
          image = "grafana/tempo:2.6.1"
          args  = ["-config.file=/etc/tempo/tempo.yaml"]
          port { container_port = 3200 }
          port { container_port = 4317 }
          volume_mount {
            name       = "config-volume"
            mount_path = "/etc/tempo"
          }
          resources {
            limits = { memory = "256Mi", cpu = "250m" }
          }
        }
        volume {
          name = "config-volume"
          config_map { name = kubernetes_config_map.tempo_config.metadata[0].name }
        }
      }
    }
  }
}

# ── [2-3] Tempo Service（OTLP受信 ＆ Grafanaクエリ公開） ──
resource "kubernetes_service" "tempo" {
  metadata {
    name      = "tempo-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    selector = { app = "tempo" }
    port {
      name        = "http-query"
      port        = 3200
      target_port = 3200
    }
    port {
      name        = "otlp-grpc"
      port        = 4317
      target_port = 4317
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ③ Loki（構造化ログ集約・検索エンジン）                                  │
# │  ├─ 役割       ：PromtailからPushされるJSON構造化ログをインデックス化   │
# │  └─ 内部公開   ：ClusterIP (loki-svc:3100) でログ受信・Grafana検索提供  │
# └─────────────────────────────────────────────────────────────────────────┘

# ── [3-1] Loki Deployment ──
resource "kubernetes_deployment" "loki" {
  metadata {
    name      = "loki"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = { app = "loki" }
    }
    template {
      metadata {
        labels = { app = "loki" }
      }
      spec {
        container {
          name  = "loki"
          image = "grafana/loki:3.2.1"
          args  = ["-config.file=/etc/loki/local-config.yaml"]
          port { container_port = 3100 }
          resources {
            limits = { memory = "256Mi", cpu = "250m" }
          }
        }
      }
    }
  }
}

# ── [3-2] Loki Service ──
resource "kubernetes_service" "loki" {
  metadata {
    name      = "loki-svc"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    selector = { app = "loki" }
    port {
      port        = 3100
      target_port = 3100
    }
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ④ Promtail（コンテナログ収集エージェント）                              │
# │  ├─ 収集対象   ：ノードの /var/log/pods から iot-server のログを監視    │
# │  ├─ パース処理 ：CRIフォーマットを剥がして生のJSONログを抽出            │
# │  └─ 転送先     ：loki-svc:3100 (/loki/api/v1/push) へリアルタイム送信   │
# └─────────────────────────────────────────────────────────────────────────┘

# ── [4-1] Promtail スクレイプ設定（iot-server Podの標準出力を抽出） ──
resource "kubernetes_config_map" "promtail_config" {
  metadata {
    name      = "promtail-config"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  data = {
    "promtail.yaml" = <<-EOT
      server:
        http_listen_port: 9080
      clients:
        - url: http://loki-svc:3100/loki/api/v1/push
      scrape_configs:
        - job_name: kubernetes-pods
          pipeline_stages:
            - cri: {}
          static_configs:
            - targets: [localhost]
              labels:
                job: iot-server
                __path__: /var/log/pods/iot-monitoring_iot-server*/*/*.log
    EOT
  }
}

# ── [4-2] Promtail Deployment（hostPathでノード上のPodログを直接読み取り） ──
resource "kubernetes_deployment" "promtail" {
  metadata {
    name      = "promtail"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }
  spec {
    replicas = 1
    selector { match_labels = { app = "promtail" } }
    template {
      metadata { labels = { app = "promtail" } }
      spec {
        container {
          name  = "promtail"
          image = "grafana/promtail:3.2.1"
          args  = ["-config.file=/etc/promtail/promtail.yaml"]
          volume_mount {
            name       = "config"
            mount_path = "/etc/promtail"
          }
          volume_mount {
            name       = "pods"
            mount_path = "/var/log/pods"
            read_only  = true
          }
          resources {
            requests = { memory = "32Mi", cpu = "10m" }
            limits   = { memory = "128Mi", cpu = "100m" }
          }
        }
        volume {
          name = "config"
          config_map { name = kubernetes_config_map.promtail_config.metadata[0].name }
        }
        volume {
          name = "pods"
          host_path { path = "/var/log/pods" }
        }
      }
    }
  }
}
