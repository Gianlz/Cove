# Rendered by observability.sh into .run/prometheus.yml
global:
  scrape_interval: 15s
  evaluation_interval: 15s

scrape_configs:
  - job_name: cove
    static_configs:
      - targets: ["@COVE_METRICS_TARGET@"]
        labels:
          instance: cove
  - job_name: prometheus
    static_configs:
      - targets: ["127.0.0.1:@PROMETHEUS_PORT@"]
  - job_name: loki
    static_configs:
      - targets: ["127.0.0.1:@LOKI_PORT@"]
