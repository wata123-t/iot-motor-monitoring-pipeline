# 1. データソース自動登録用 ConfigMap (InfluxDB / Prometheus / Loki / Tempo)
resource "kubernetes_config_map" "grafana_datasources" {
  metadata {
    name      = "grafana-datasources"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }

  data = {
    "datasources.yaml" = file("${path.module}/datasources.yaml")
  }
}

# 2. ダッシュボード自動読み込み設定用 ConfigMap
resource "kubernetes_config_map" "grafana_dashboard_provider" {
  metadata {
    name      = "grafana-dashboard-provider"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }

  data = {
    "dashboards.yaml" = <<-EOT
      apiVersion: 1
      providers:
        - name: 'IoT Predictive Maintenance'
          orgId: 1
          folder: ''
          type: file
          disableDeletion: false
          editable: true
          options:
            path: /var/lib/grafana/dashboards
    EOT
  }
}

# 3. 保存した2つのダッシュボードJSONを格納する ConfigMap
resource "kubernetes_config_map" "grafana_dashboards_json" {
  metadata {
    name      = "grafana-dashboards-json"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }

  data = {
    # ↓ dashboards/ 内の実際のファイル名に合わせてください
    "sre-dashboard.json"     = file("${path.module}/dashboards/sre-dashboard.json")
    "factory-dashboard.json" = file("${path.module}/dashboards/factory-dashboard.json")
  }
}

