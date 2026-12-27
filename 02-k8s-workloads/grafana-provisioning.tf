# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ① データソース自動登録用 ConfigMap（grafana-datasources）               │
# │  ├─ 読み込み元 ：外部定義ファイル（datasources.yaml）をfile()関数で注入 │
# │  └─ 登録対象   ：InfluxDB / Prometheus / Loki / Tempo の4種を自動接続   │
# └─────────────────────────────────────────────────────────────────────────┘
resource "kubernetes_config_map" "grafana_datasources" {
  metadata {
    name      = "grafana-datasources"
    namespace = kubernetes_namespace.iot.metadata[0].name
  }

  data = {
    "datasources.yaml" = file("${path.module}/datasources.yaml")
  }
}

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ② ダッシュボードプロバイダ設定用 ConfigMap（grafana-dashboard-provider） │
# │  ├─ 役割       ：Grafana起動時にJSONファイルを読み込む監視パスを指定    │
# │  └─ 監視対象   ：/var/lib/grafana/dashboards 配下のJSONを自動ロード     │
# └─────────────────────────────────────────────────────────────────────────┘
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

# ┌─────────────────────────────────────────────────────────────────────────┐
# │ ③ ダッシュボード定義JSON格納用 ConfigMap（grafana-dashboards-json）     │
# │  ├─ sre-dashboard.json     ：システム健全性（LGTM・レイテンシ）監視画面 │
# │  └─ factory-dashboard.json ：工場モーター10台の振動・RUL・異常監視画面  │
# └─────────────────────────────────────────────────────────────────────────┘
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
