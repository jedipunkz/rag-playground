# ---------------------------------------------------------------------------
# Dataform の実行失敗は既定では誰にも通知されない。
# ログベース指標 + アラートで最低限の検知を用意する。
#
# 注意: フィルタは実際に出力されるログを見て調整すること。
# 初回デプロイ後に Logs Explorer で
#   resource.type="dataform.googleapis.com/Repository"
# を確認し、失敗イベントの構造に合わせて絞り込むのが確実。
# ---------------------------------------------------------------------------
resource "google_logging_metric" "dataform_failures" {
  project = var.project_id
  name    = "${local.p}dataform_workflow_failures"

  description = "Dataform ワークフロー実行のエラーログ件数"

  filter = <<-EOT
    resource.type="dataform.googleapis.com/Repository"
    resource.labels.repository_id="${google_dataform_repository.this.name}"
    severity>=ERROR
  EOT

  metric_descriptor {
    metric_kind = "DELTA"
    value_type  = "INT64"
    unit        = "1"
  }
}

resource "google_monitoring_notification_channel" "email" {
  count = var.alert_email == "" ? 0 : 1

  project      = var.project_id
  display_name = "knowledge-rag alerts"
  type         = "email"

  labels = {
    email_address = var.alert_email
  }
}

resource "google_monitoring_alert_policy" "dataform_failed" {
  count = var.alert_email == "" ? 0 : 1

  project      = var.project_id
  display_name = "knowledge-rag: Dataform workflow failed"
  combiner     = "OR"

  documentation {
    content   = <<-EOT
      knowledge RAG のパイプライン実行が失敗した。

      確認順:
      1. Dataform コンソールでどのアクションが落ちたか
      2. assertion 失敗なら knowledge.claims の品質異常。下流への配信は止まっている
      3. RESOURCE_EXHAUSTED なら AI 関数のクォータ。extract_batch_size を下げる
      4. ops.pipeline_health のバックログ件数が単調増加していないか
    EOT
    mime_type = "text/markdown"
  }

  conditions {
    display_name = "Dataform error logs > 0"

    condition_threshold {
      filter          = "resource.type=\"dataform.googleapis.com/Repository\" AND metric.type=\"logging.googleapis.com/user/${google_logging_metric.dataform_failures.name}\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"

      aggregations {
        alignment_period   = "300s"
        per_series_aligner = "ALIGN_SUM"
      }
    }
  }

  notification_channels = [google_monitoring_notification_channel.email[0].id]

  alert_strategy {
    auto_close = "3600s"
  }
}
