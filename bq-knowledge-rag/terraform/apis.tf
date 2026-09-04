locals {
  services = [
    "bigquery.googleapis.com",
    "bigqueryconnection.googleapis.com",
    "aiplatform.googleapis.com",
    "pubsub.googleapis.com",
    "dataform.googleapis.com",
    "secretmanager.googleapis.com",
    "monitoring.googleapis.com",
    "logging.googleapis.com",
  ]
}

resource "google_project_service" "this" {
  for_each = toset(local.services)

  project = var.project_id
  service = each.value

  # 誤って terraform destroy した際に API まで無効化されると影響範囲が大きいため残す。
  disable_on_destroy = false
}
