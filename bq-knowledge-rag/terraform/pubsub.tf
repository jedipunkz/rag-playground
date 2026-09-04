# ---------------------------------------------------------------------------
# Slack イベントの受け口。
# 取り込み側（Slack アプリ / Cloud Run の受け口）はこの構成の対象外だが、
# そこから publish される先としてトピックとサブスクリプションを用意する。
#
# BigQuery サブスクリプションを使うと Dataflow を挟まずに raw へ直接書ける。
# ---------------------------------------------------------------------------
resource "google_pubsub_topic" "slack_events" {
  project = var.project_id
  name    = "${local.p}slack-events"

  message_retention_duration = "604800s" # 7 日。BQ 書き込みが詰まった際の再送猶予

  depends_on = [google_project_service.this]
}

resource "google_pubsub_topic" "slack_events_dlq" {
  project = var.project_id
  name    = "${local.p}slack-events-dlq"

  message_retention_duration = "604800s"

  depends_on = [google_project_service.this]
}

# BigQuery サブスクリプションが raw テーブルへ書き込むための権限。
# Pub/Sub サービスエージェントに付与する必要がある。
resource "google_bigquery_table_iam_member" "pubsub_writer" {
  project    = var.project_id
  dataset_id = google_bigquery_table.slack_events.dataset_id
  table_id   = google_bigquery_table.slack_events.table_id
  role       = "roles/bigquery.dataEditor"
  member     = local.pubsub_service_agent
}

resource "google_project_iam_member" "pubsub_metadata_viewer" {
  project = var.project_id
  role    = "roles/bigquery.metadataViewer"
  member  = local.pubsub_service_agent
}

resource "google_pubsub_subscription" "slack_events_to_bq" {
  project = var.project_id
  name    = "${local.p}slack-events-to-bq"
  topic   = google_pubsub_topic.slack_events.id

  bigquery_config {
    table = "${var.project_id}.${google_bigquery_table.slack_events.dataset_id}.${google_bigquery_table.slack_events.table_id}"

    # トピックスキーマを使わず、本文を data 列に JSON 文字列としてそのまま入れる。
    # Slack のイベント形状変更に取り込み側を追随させずに済み、
    # パースは下流（Dataform の stg.messages）で行える。
    use_topic_schema = false
    write_metadata   = true
  }

  # 恒久的に書き込めないメッセージを DLQ へ逃がす。
  dead_letter_policy {
    dead_letter_topic     = google_pubsub_topic.slack_events_dlq.id
    max_delivery_attempts = 10
  }

  retry_policy {
    minimum_backoff = "10s"
    maximum_backoff = "600s"
  }

  expiration_policy {
    ttl = "" # 無期限。放置で消えると取りこぼしに気付けないため
  }

  depends_on = [
    google_bigquery_table_iam_member.pubsub_writer,
    google_project_iam_member.pubsub_metadata_viewer,
  ]
}

# DLQ に溜まったものを後から調べられるように保持だけしておく。
resource "google_pubsub_subscription" "slack_events_dlq_hold" {
  project = var.project_id
  name    = "${local.p}slack-events-dlq-hold"
  topic   = google_pubsub_topic.slack_events_dlq.id

  message_retention_duration = "604800s"

  expiration_policy {
    ttl = ""
  }
}
