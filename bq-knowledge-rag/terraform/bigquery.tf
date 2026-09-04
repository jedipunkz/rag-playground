# ---------------------------------------------------------------------------
# データセット
#   raw       : Pub/Sub からの生イベント。RAG の検索対象にはしない。
#   stg       : スレッド再構成と LLM 抽出の中間生成物。
#   knowledge : エージェントが検索する唯一のレイヤ。
#   meta      : 取り込み制御と機械的な一次情報（IaC/CMDB からの同期）。
#   ops       : パイプライン自身の健全性メトリクス。
# ---------------------------------------------------------------------------
resource "google_bigquery_dataset" "this" {
  for_each = local.datasets

  project    = var.project_id
  dataset_id = each.value
  location   = var.bq_location

  description = "knowledge RAG pipeline: ${each.key}"

  labels = {
    component = "knowledge-rag"
    layer     = each.key
  }

  depends_on = [google_project_service.this]
}

# ---------------------------------------------------------------------------
# BigQuery -> Vertex AI 接続
# AI.GENERATE_TABLE / AI.EMBED はこの接続経由でモデルを呼ぶ。
# ---------------------------------------------------------------------------
resource "google_bigquery_connection" "vertex" {
  project       = var.project_id
  connection_id = "${local.p}vertex-ai"
  location      = local.connection_location
  friendly_name = "Vertex AI connection for knowledge RAG"

  cloud_resource {}

  depends_on = [google_project_service.this]
}

# 接続に紐づくサービスアカウントへ Vertex AI 呼び出し権限を与える。
# これを忘れると AI.* 関数が権限エラーで失敗する。
resource "google_project_iam_member" "connection_aiplatform_user" {
  project = var.project_id
  role    = "roles/aiplatform.user"
  member  = "serviceAccount:${google_bigquery_connection.vertex.cloud_resource[0].service_account_id}"
}

# ---------------------------------------------------------------------------
# raw.slack_events
# Pub/Sub の BigQuery サブスクリプションが直接書き込む。スキーマは
# write_metadata = true のときに Pub/Sub が期待する列構成に合わせている。
# ---------------------------------------------------------------------------
resource "google_bigquery_table" "slack_events" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.this["raw"].dataset_id
  table_id   = "slack_events"

  description = "Slack Events API のイベントを Pub/Sub 経由でそのまま保持する生ログ。検索対象外。"

  deletion_protection = true

  time_partitioning {
    type                     = "DAY"
    field                    = "publish_time"
    expiration_ms            = var.raw_table_expiration_days > 0 ? var.raw_table_expiration_days * 24 * 60 * 60 * 1000 : null
    require_partition_filter = false
  }

  clustering = ["subscription_name"]

  schema = jsonencode([
    { name = "subscription_name", type = "STRING", mode = "NULLABLE", description = "書き込み元サブスクリプション" },
    { name = "message_id", type = "STRING", mode = "NULLABLE", description = "Pub/Sub メッセージ ID。重複排除キー" },
    { name = "publish_time", type = "TIMESTAMP", mode = "NULLABLE", description = "Pub/Sub への発行時刻" },
    { name = "data", type = "STRING", mode = "NULLABLE", description = "Slack イベントの JSON 本文" },
    { name = "attributes", type = "STRING", mode = "NULLABLE", description = "メッセージ属性の JSON" },
  ])
}

# ---------------------------------------------------------------------------
# meta.* : 人手・外部システムが投入する制御テーブル
# ---------------------------------------------------------------------------
resource "google_bigquery_table" "channel_allowlist" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.this["meta"].dataset_id
  table_id   = "channel_allowlist"

  description = "取り込み対象チャンネル。ここに無いチャンネルは一切 knowledge 層に入らない。"

  deletion_protection = false

  schema = jsonencode([
    { name = "channel_id", type = "STRING", mode = "REQUIRED" },
    { name = "channel_name", type = "STRING", mode = "NULLABLE" },
    { name = "weight", type = "FLOAT", mode = "NULLABLE", description = "信頼度の重み。#incident 系は高く、雑談系は低く" },
    { name = "visibility", type = "STRING", mode = "NULLABLE", description = "public / internal / restricted。claim まで伝播させる" },
    { name = "enabled", type = "BOOLEAN", mode = "NULLABLE" },
  ])
}

resource "google_bigquery_table" "users" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.this["meta"].dataset_id
  table_id   = "users"

  description = "発言者のメタ情報。権威スコアの算出に使う。"

  deletion_protection = false

  schema = jsonencode([
    { name = "user_id", type = "STRING", mode = "REQUIRED" },
    { name = "display_name", type = "STRING", mode = "NULLABLE" },
    { name = "is_bot", type = "BOOLEAN", mode = "NULLABLE" },
    { name = "authority_weight", type = "FLOAT", mode = "NULLABLE", description = "そのサービスのオーナーなら高い。CODEOWNERS 等から同期する" },
  ])
}

resource "google_bigquery_table" "machine_facts" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.this["meta"].dataset_id
  table_id   = "machine_facts"

  description = <<-EOT
    IaC / CMDB / オンコールツールから同期した機械的な一次情報。
    人間の発話から抽出した claim をこれと突合し、一致すれば verified_by=machine、
    矛盾すれば disputed に落とす。人間側が機械側を上書きすることはない。
  EOT

  deletion_protection = false

  schema = jsonencode([
    { name = "subject", type = "STRING", mode = "REQUIRED" },
    { name = "predicate", type = "STRING", mode = "REQUIRED" },
    { name = "object", type = "STRING", mode = "NULLABLE" },
    { name = "scope", type = "STRING", mode = "NULLABLE" },
    { name = "source", type = "STRING", mode = "NULLABLE", description = "terraform / k8s / oncall / codeowners など" },
    { name = "synced_at", type = "TIMESTAMP", mode = "NULLABLE" },
  ])
}

# ---------------------------------------------------------------------------
# knowledge.claims : エージェントが検索する唯一のテーブル
#
# 器（DDL）は Terraform、中身（行）は Dataform という分担にしている。
# Dataform の type:"table" は毎回 CREATE OR REPLACE を発行し、
# ベクトルインデックスを消してしまうため、このテーブルは Dataform に作らせない。
# ---------------------------------------------------------------------------
resource "google_bigquery_table" "claims" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.this["knowledge"].dataset_id
  table_id   = "claims"

  description = "検証済みの主張（claim）。1 行 1 事実。RAG の検索対象はここだけ。"

  deletion_protection = true

  # ベクトル検索のプレフィルタで必ず使う列でクラスタリングしておく。
  clustering = ["status", "scope", "subject"]

  schema = jsonencode([
    { name = "claim_id", type = "STRING", mode = "REQUIRED", description = "subject/predicate/scope から導出した安定 ID" },

    { name = "subject", type = "STRING", mode = "REQUIRED", description = "対象エンティティ（サービス名など）" },
    { name = "predicate", type = "STRING", mode = "REQUIRED", description = "属性名（runbook.escalation, slo.latency_p99 など）" },
    { name = "object", type = "STRING", mode = "NULLABLE", description = "値・内容" },
    { name = "scope", type = "STRING", mode = "NULLABLE", description = "production / staging / global など適用範囲" },

    { name = "text", type = "STRING", mode = "NULLABLE", description = "埋め込み対象の正規化文。subject/predicate/object を自然文化したもの" },

    { name = "status", type = "STRING", mode = "REQUIRED", description = "active / disputed / retired" },
    { name = "confidence", type = "FLOAT", mode = "NULLABLE", description = "0.0-1.0。権威・確証・鮮度・ヘッジ表現の合成" },
    { name = "verified_by", type = "STRING", mode = "REQUIRED", description = "none / human / machine" },
    { name = "hedged", type = "BOOLEAN", mode = "NULLABLE", description = "「たぶん」等のヘッジ表現を伴っていたか" },

    { name = "visibility", type = "STRING", mode = "NULLABLE", description = "由来チャンネルの可視性。配信時のアクセス制御に使う" },

    { name = "observed_at", type = "TIMESTAMP", mode = "NULLABLE", description = "この内容が最後に観測された時刻" },
    { name = "first_seen_at", type = "TIMESTAMP", mode = "NULLABLE" },
    { name = "reviewed_at", type = "TIMESTAMP", mode = "NULLABLE", description = "人間が最後に承認した時刻。TTL の起点" },
    { name = "updated_at", type = "TIMESTAMP", mode = "NULLABLE" },

    { name = "prev_object", type = "STRING", mode = "NULLABLE", description = "直前の値。1 キー 1 行で保持するため、履歴はここと review_queue に残る" },

    { name = "source_url", type = "STRING", mode = "NULLABLE" },
    { name = "source_channel_id", type = "STRING", mode = "NULLABLE" },
    { name = "source_thread_key", type = "STRING", mode = "NULLABLE" },

    { name = "embedding", type = "FLOAT", mode = "REPEATED", description = "ARRAY<FLOAT64>。ベクトルインデックスの対象列" },
    { name = "embedding_hash", type = "STRING", mode = "NULLABLE", description = "埋め込み生成時の text のハッシュ。差分検出に使う" },
    { name = "embedding_status", type = "STRING", mode = "NULLABLE", description = "AI.EMBED の status。空文字以外は次回実行で再試行される" },
  ])
}

# ---------------------------------------------------------------------------
# knowledge.review_queue : 人間承認ループのキュー
# 新規 claim・実質変更のあった claim・TTL 切れがここに積まれる。
# ---------------------------------------------------------------------------
resource "google_bigquery_table" "review_queue" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.this["knowledge"].dataset_id
  table_id   = "review_queue"

  description = "人間に確認を求める claim のキュー。承認 bot がここを読み、結果を claims に書き戻す。"

  deletion_protection = false

  schema = jsonencode([
    { name = "claim_id", type = "STRING", mode = "REQUIRED" },
    { name = "reason", type = "STRING", mode = "REQUIRED", description = "new / changed / disputed / ttl_expired" },
    { name = "subject", type = "STRING", mode = "NULLABLE" },
    { name = "predicate", type = "STRING", mode = "NULLABLE" },
    { name = "object", type = "STRING", mode = "NULLABLE" },
    { name = "prev_object", type = "STRING", mode = "NULLABLE" },
    { name = "source_url", type = "STRING", mode = "NULLABLE" },
    { name = "queued_at", type = "TIMESTAMP", mode = "NULLABLE" },
  ])
}
