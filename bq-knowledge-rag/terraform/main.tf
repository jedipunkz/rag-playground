data "google_project" "this" {
  project_id = var.project_id
}

locals {
  p = var.dataset_prefix

  datasets = {
    raw       = "${local.p}raw"
    stg       = "${local.p}stg"
    knowledge = "${local.p}knowledge"
    meta      = "${local.p}meta"
    ops       = "${local.p}ops"
  }

  # BigQuery 接続はデータセットと同じロケーションに置く必要がある。
  connection_location = var.bq_location

  pubsub_service_agent   = "serviceAccount:service-${data.google_project.this.number}@gcp-sa-pubsub.iam.gserviceaccount.com"
  dataform_service_agent = "serviceAccount:service-${data.google_project.this.number}@gcp-sa-dataform.iam.gserviceaccount.com"
}
