output "datasets" {
  description = "作成した BigQuery データセット。"
  value       = { for k, v in google_bigquery_dataset.this : k => v.dataset_id }
}

output "claims_table" {
  description = "エージェントが検索する唯一のテーブル。"
  value       = "${var.project_id}.${google_bigquery_table.claims.dataset_id}.${google_bigquery_table.claims.table_id}"
}

output "vertex_connection_id" {
  description = "AI.* 関数に渡す connection_id（<location>.<connection_id> 形式）。"
  value       = "${google_bigquery_connection.vertex.location}.${google_bigquery_connection.vertex.connection_id}"
}

output "vertex_connection_service_account" {
  description = "接続に紐づく SA。Vertex AI 権限はこれに付いている。"
  value       = google_bigquery_connection.vertex.cloud_resource[0].service_account_id
}

output "slack_events_topic" {
  description = "Slack イベントの publish 先トピック。"
  value       = google_pubsub_topic.slack_events.id
}

output "dataform_repository" {
  description = "Dataform リポジトリ名。"
  value       = google_dataform_repository.this.name
}

output "dataform_service_account" {
  description = "Dataform の実行 SA。"
  value       = google_service_account.dataform.email
}

output "agent_required_roles" {
  description = <<-EOT
    エージェント（この構成の対象外）が claims を検索するために、
    そのサービスアカウントへ付与すべき権限。最小権限は以下の 3 つ。
  EOT
  value = {
    project_level    = ["roles/bigquery.jobUser"]
    dataset_level    = { "${google_bigquery_dataset.this["knowledge"].dataset_id}" = "roles/bigquery.dataViewer" }
    connection_level = { "${google_bigquery_connection.vertex.location}.${google_bigquery_connection.vertex.connection_id}" = "roles/bigquery.connectionUser" }
  }
}
