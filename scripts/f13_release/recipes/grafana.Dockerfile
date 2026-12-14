ARG GRAFANA_BASE
FROM ${GRAFANA_BASE}
USER 0
# Candidate excludes only the unused Tempo plugin. Prometheus/Loki remain installed.
RUN test -f /usr/share/grafana/data/plugins-bundled/tempo/gpx_grafana-tempo-datasource_linux_amd64 && rm -rf /usr/share/grafana/data/plugins-bundled/tempo
USER 472
