variable "project_id" {
  type        = string
  description = "デプロイ先の Google Cloud プロジェクト ID。"
}

variable "region" {
  type        = string
  description = "Pub/Sub・Dataform・BigQuery 接続を配置するリージョン。"
  default     = "us-central1"
}

variable "bq_location" {
  type        = string
  description = <<-EOT
    BigQuery データセットのロケーション。BigQuery 接続および
    Vertex AI のエンドポイントと整合させること（例: US, EU, asia-northeast1）。
    マルチリージョン US 以外を選ぶ場合、利用可能なモデルが限られる点に注意。
  EOT
  default     = "US"
}

variable "dataset_prefix" {
  type        = string
  description = "作成するデータセット名の接頭辞。複数環境を同居させる場合に使う。"
  default     = ""
}

variable "gemini_endpoint" {
  type        = string
  description = "claim 抽出に使う Gemini のエンドポイント名。"
  default     = "gemini-2.5-flash"
}

variable "embedding_endpoint" {
  type        = string
  description = "埋め込み生成に使うエンドポイント名。次元数を変えるとベクトルインデックスの再作成が必要。"
  default     = "text-embedding-005"
}

variable "embedding_dimensions" {
  type        = number
  description = "embedding_endpoint が返す次元数。claims.embedding の要素数と一致させる。"
  default     = 768
}

variable "extract_batch_size" {
  type        = number
  description = <<-EOT
    1 回の Dataform 実行で LLM 抽出にかけるスレッド数の上限。
    BigQuery の rows-per-job クォータに収まる値にする。未処理分は次回実行で消化される。
  EOT
  default     = 500
}

variable "embed_batch_size" {
  type        = number
  description = "1 回の実行で埋め込みを生成する claim 数の上限。"
  default     = 1000
}

variable "thread_lookback_days" {
  type        = number
  description = <<-EOT
    スレッド再構成時に遡る日数。Slack のスレッドは後から返信が付き結論が変わるため、
    単純なウォーターマークではなくこのウィンドウを毎回作り直す。
  EOT
  default     = 7
}

variable "claim_ttl_days" {
  type        = number
  description = "この日数を超えて再確認されていない active な claim を要再確認として検出する閾値。"
  default     = 180
}

variable "dataform_git_remote_url" {
  type        = string
  description = "Dataform リポジトリが参照する Git リモート URL（例: https://github.com/<org>/<repo>.git）。"
}

variable "dataform_git_default_branch" {
  type        = string
  description = "Dataform がコンパイル対象にするブランチ。"
  default     = "main"
}

variable "dataform_git_token_secret_version" {
  type        = string
  description = <<-EOT
    Git リモートへの認証トークンを保持する Secret Manager のバージョン名。
    例: projects/<project>/secrets/dataform-git-token/versions/latest
  EOT
}

variable "dataform_workspace_subdirectory" {
  type        = string
  description = "Git リポジトリ内で Dataform プロジェクトが置かれているディレクトリ。"
  default     = "bq-knowledge-rag/dataform"
}

variable "enable_dataform_schedule" {
  type        = bool
  description = "false にするとリリース構成とワークフロー構成を作らない（コンソールで手動運用する場合）。"
  default     = true
}

variable "compile_cron" {
  type        = string
  description = "Dataform のコンパイル（リリース構成）スケジュール。time_zone で解釈される。"
  default     = "0 1 * * *"
}

variable "run_cron" {
  type        = string
  description = "Dataform のワークフロー実行スケジュール。time_zone で解釈される。"
  default     = "30 2 * * *"
}

variable "schedule_time_zone" {
  type        = string
  description = "compile_cron / run_cron を解釈するタイムゾーン。"
  default     = "Asia/Tokyo"
}

variable "alert_email" {
  type        = string
  description = "Dataform 実行失敗の通知先メールアドレス。空文字なら通知チャネルを作らない。"
  default     = ""
}

variable "raw_table_expiration_days" {
  type        = number
  description = <<-EOT
    raw.slack_events のパーティション保持日数。原文は再抽出のために残すが、
    無期限保持はコストとリスクの両方になるため既定で上限を設ける。0 で無期限。
  EOT
  default     = 730
}
