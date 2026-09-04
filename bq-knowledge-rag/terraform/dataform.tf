# ---------------------------------------------------------------------------
# Dataform 実行用のサービスアカウント
# 既定の Dataform サービスエージェントをそのまま使うと権限が広くなりがちなので、
# 必要なデータセットにだけ権限を持つ専用 SA を用意する。
# ---------------------------------------------------------------------------
resource "google_service_account" "dataform" {
  project      = var.project_id
  account_id   = "${local.p}dataform-runner"
  display_name = "Dataform runner for knowledge RAG"
}

# Dataform サービスエージェントを明示的に作る。
# カスタム SA に成り代わるために必要。
resource "google_project_service_identity" "dataform" {
  provider = google-beta
  project  = var.project_id
  service  = "dataform.googleapis.com"

  depends_on = [google_project_service.this]
}

resource "google_service_account_iam_member" "dataform_agent_impersonates_runner" {
  service_account_id = google_service_account.dataform.name
  role               = "roles/iam.serviceAccountTokenCreator"
  member             = local.dataform_service_agent

  depends_on = [google_project_service_identity.dataform]
}

# クエリジョブの実行権限
resource "google_project_iam_member" "dataform_job_user" {
  project = var.project_id
  role    = "roles/bigquery.jobUser"
  member  = "serviceAccount:${google_service_account.dataform.email}"
}

# AI.* 関数から Vertex AI 接続を使うための権限
resource "google_bigquery_connection_iam_member" "dataform_connection_user" {
  project       = var.project_id
  location      = google_bigquery_connection.vertex.location
  connection_id = google_bigquery_connection.vertex.connection_id
  role          = "roles/bigquery.connectionUser"
  member        = "serviceAccount:${google_service_account.dataform.email}"
}

# raw と meta は読むだけ。書き込みは stg / knowledge / ops のみ。
resource "google_bigquery_dataset_iam_member" "dataform_reader" {
  for_each = toset(["raw", "meta"])

  project    = var.project_id
  dataset_id = google_bigquery_dataset.this[each.value].dataset_id
  role       = "roles/bigquery.dataViewer"
  member     = "serviceAccount:${google_service_account.dataform.email}"
}

resource "google_bigquery_dataset_iam_member" "dataform_editor" {
  for_each = toset(["stg", "knowledge", "ops"])

  project    = var.project_id
  dataset_id = google_bigquery_dataset.this[each.value].dataset_id
  role       = "roles/bigquery.dataEditor"
  member     = "serviceAccount:${google_service_account.dataform.email}"
}

# ---------------------------------------------------------------------------
# Dataform リポジトリ
# ---------------------------------------------------------------------------
resource "google_dataform_repository" "this" {
  provider = google-beta

  project = var.project_id
  region  = var.region
  name    = "${local.p}knowledge-rag"

  service_account = google_service_account.dataform.email

  git_remote_settings {
    url                                 = var.dataform_git_remote_url
    default_branch                      = var.dataform_git_default_branch
    authentication_token_secret_version = var.dataform_git_token_secret_version
  }

  workspace_compilation_overrides {
    default_database = var.project_id
  }

  depends_on = [
    google_project_service.this,
    google_service_account_iam_member.dataform_agent_impersonates_runner,
  ]
}

# ---------------------------------------------------------------------------
# リリース構成: どのブランチをいつコンパイルするか
# ---------------------------------------------------------------------------
resource "google_dataform_repository_release_config" "prod" {
  provider = google-beta
  count    = var.enable_dataform_schedule ? 1 : 0

  project    = var.project_id
  region     = var.region
  repository = google_dataform_repository.this.name
  name       = "production"

  git_commitish = var.dataform_git_default_branch
  cron_schedule = var.compile_cron
  time_zone     = var.schedule_time_zone

  code_compilation_config {
    default_database = var.project_id
    default_schema   = local.datasets.stg
    default_location = var.bq_location
    assertion_schema = local.datasets.ops

    vars = {
      project_id           = var.project_id
      raw_dataset          = local.datasets.raw
      stg_dataset          = local.datasets.stg
      knowledge_dataset    = local.datasets.knowledge
      meta_dataset         = local.datasets.meta
      ops_dataset          = local.datasets.ops
      bq_location          = var.bq_location
      vertex_connection    = "${local.connection_location}.${google_bigquery_connection.vertex.connection_id}"
      gemini_endpoint      = var.gemini_endpoint
      embedding_endpoint   = var.embedding_endpoint
      embedding_dimensions = tostring(var.embedding_dimensions)
      extract_batch_size   = tostring(var.extract_batch_size)
      embed_batch_size     = tostring(var.embed_batch_size)
      thread_lookback_days = tostring(var.thread_lookback_days)
      claim_ttl_days       = tostring(var.claim_ttl_days)
    }
  }
}

# ---------------------------------------------------------------------------
# ワークフロー構成: コンパイル結果をいつ実行するか
# ---------------------------------------------------------------------------
resource "google_dataform_repository_workflow_config" "daily" {
  provider = google-beta
  count    = var.enable_dataform_schedule ? 1 : 0

  project        = var.project_id
  region         = var.region
  repository     = google_dataform_repository.this.name
  name           = "daily"
  release_config = google_dataform_repository_release_config.prod[0].id

  cron_schedule = var.run_cron
  time_zone     = var.schedule_time_zone

  invocation_config {
    included_tags                            = ["daily"]
    transitive_dependencies_included         = true
    fully_refresh_incremental_tables_enabled = false
    service_account                          = google_service_account.dataform.email
  }
}
