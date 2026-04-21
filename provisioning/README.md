For more information see [Provision dashboards and data sources](https://grafana.com/tutorials/provision-dashboards-and-data-sources/)

## Federated VictoriaLogs (multiple endpoints, one Grafana datasource)

Instant log queries are executed against the main `url` and each entry in `jsonData.remoteClusters`; results are merged, sorted by time (newest first), and truncated to the configured `maxLines`.

```yaml
apiVersion: 1
datasources:
  - name: VictoriaLogs
    type: victoriametrics-logs-datasource
    access: proxy
    url: http://victorialogs-a:9428
    jsonData:
      # primaryClusterName: dc-a   # optional: label for main url in vl_cluster (default: primary)
      remoteClusters:
        - name: cluster-b
          url: http://victorialogs-b:9428
      # federatedPartialOk: true   # optional: return partial data if one cluster fails
```
