# bq-knowledge-rag

Slack の会話から「システムに関する正しい情報」だけを抽出・検証して BigQuery に蓄積し、
LLM エージェントがそれを検索できる状態に保つためのパイプライン一式です。

生ログをそのままベクトル化するのではなく、**取り込み層と知識層を分離**し、
知識層には検証を通った主張（claim）だけを入れます。

```
Slack ─► Pub/Sub ─► BQ raw ─[Dataform]─► BQ knowledge.claims ◄── エージェント
                                          (+ vector index)         │
                                                                   ▼
                                                             Vertex AI Gemini
```

Slack アプリ側の受け口とエージェント本体（Cloud Run）はこのディレクトリの対象外です。
必要なのはトピックへ publish することと、claims を読む権限だけです。

## なぜこの形か

| 課題 | この構成での対処 |
|---|---|
| 人間の書いた情報には誤り・雑談・古い決定が混ざる | raw と knowledge を分離し、knowledge には claim だけを入れる |
| チャンク分割だと古い記述を消せない | 1 事実 1 行のテーブルにし、キー単位で更新・失効させる |
| 誰の発言をどれだけ信じるか | チャンネル・発言者・関与人数・リアクション・ヘッジ表現を合成した confidence |
| そもそも人間より正確なソースがある | `meta.machine_facts` と突合し、矛盾したら人間側を disputed に落とす |
| 情報は放置すると腐る | TTL 超過を検出して人間承認キューに積む |
| 壊れたデータが静かに配信される | Dataform の assertion で止める |

## ディレクトリ

```
terraform/                 器（データセット・テーブル DDL・接続・Pub/Sub・スケジュール・監視）
dataform/                  中身（スレッド再構成・LLM 抽出・MERGE・埋め込み・品質ゲート）
  definitions/sources/     既存テーブルの宣言
  definitions/stg/         中間生成物
  definitions/knowledge/   claims への反映
  definitions/ops/         パイプライン自身の健全性メトリクス
```

### なぜ Terraform と Dataform で分かれているのか

`knowledge.claims` の **DDL は Terraform、行は Dataform** という分担にしています。

Dataform の `type: "table"` は毎回 `CREATE OR REPLACE TABLE` を発行するため、
テーブルに紐づくベクトルインデックスを消してしまいます。そのため claims は
Dataform に作らせず、`type: "operations"` で MERGE / UPDATE するだけにしています。

ベクトルインデックスとリモートモデルだけは Terraform プロバイダに対応リソースが無いため、
`definitions/knowledge/bootstrap.sqlx` が冪等な DDL（`IF NOT EXISTS` と
`INFORMATION_SCHEMA.VECTOR_INDEXES` によるガード）で用意します。

| リソース | 管轄 |
|---|---|
| データセット、`claims` などのテーブル DDL、Vertex AI 接続、IAM、Pub/Sub、スケジュール、アラート | Terraform |
| リモートモデル、ベクトルインデックス | Dataform (`bootstrap.sqlx`) |
| claims の行、埋め込み、承認キュー、品質ゲート | Dataform |

## データフロー

| ノード | 種別 | 役割 |
|---|---|---|
| `raw.slack_events` | TF | Pub/Sub が直接書き込む生イベント。検索対象外 |
| `stg.messages` | view | JSON をパースし、bot・重複・許可外チャンネルを除去 |
| `stg.reactions` | view | `reaction_added` を集計。合意度の代理指標 |
| `stg.threads` | incremental | スレッド単位に再構成。**直近 N 日を毎回作り直す** |
| `stg.claim_candidates` | incremental | `AI.GENERATE_TABLE` で claim を構造化抽出 |
| `knowledge.bootstrap` | operations | リモートモデルとベクトルインデックス |
| `knowledge.claims_merge` | operations | claims へ MERGE。旧値は `prev_object` へ |
| `knowledge.claims_verify` | operations | `meta.machine_facts` と突合して昇格／降格 |
| `knowledge.claims_embeddings` | operations | 変更のあった claim の埋め込みを生成 |
| `knowledge.review_queue_refresh` | operations | 人間承認キューを作り直す |
| `ops.assert_claims` | assertion | 品質ゲート。落ちると以降が止まる |
| `ops.pipeline_health` | incremental | バックログなどの時系列メトリクス |

## 設計上、特に効いている 3 点

### 1. スレッドは増分ではなくルックバックで作り直す

Slack のスレッドには数日後に返信が付き、**結論が後から変わります**。
単純なウォーターマーク（`ts > 前回の最大値`）にすると、最初の数発言だけを見て
抽出した誤った claim が残り続けます。`thread_lookback_days` ぶんを毎回作り直し、
`uniqueKey` で上書きしています。

### 2. AI 関数は部分失敗する前提で組む

BigQuery の AI 関数は「1 クエリで全行処理される」保証がありません。
rows-per-job クォータに達すると、**クエリ自体は成功したまま**一部の行の `status` 列に
`RESOURCE EXHAUSTED` が入って返ります。これを無視すると claims が静かに歯抜けになります。

そのため抽出と埋め込みの両方で、
- 1 回の処理量を `extract_batch_size` / `embed_batch_size` で固定し
- 未処理・前回失敗・更新された行を毎回拾い直す

設計にしています。バックログは実行を重ねれば自然に解消されます。
**`ops.pipeline_health.backlog_threads` が単調増加していたら、この設計が破綻しているサイン**です。

### 3. 内容が変わった claim は検証状態を失効させる

`claims_merge` は object が変わったとき `verified_by` と `reviewed_at` をリセットします。
「一度承認したから以後も正しい」とみなさないための措置です。

## デプロイ手順

### 1. 前提

- Git リモート（このリポジトリ）にアクセスできる個人アクセストークンを Secret Manager に登録

```sh
printf '%s' "$GIT_TOKEN" | gcloud secrets create dataform-git-token --data-file=-
```

### 2. Terraform

```sh
cd terraform
cp terraform.tfvars.example terraform.tfvars   # 値を埋める
terraform init
terraform plan
terraform apply
```

出力される `agent_required_roles` が、エージェント側のサービスアカウントに必要な権限です。

### 3. meta テーブルを埋める

**`meta.channel_allowlist` が空のあいだは何も取り込まれません。** これは意図的な設計です。

```sql
INSERT INTO `<project>.meta.channel_allowlist`
  (channel_id, channel_name, weight, visibility, enabled)
VALUES
  ('C0123ABCD', 'incident-payment', 1.5, 'internal', TRUE),
  ('C0456EFGH', 'platform-design',  1.2, 'internal', TRUE);
```

`meta.users`（発言者の権威スコア）と `meta.machine_facts`（IaC / CMDB からの同期）は
任意ですが、無いと「機械による検証」が効かず、すべての claim が人間承認待ちになります。

### 4. Dataform

Dataform コンソールでワークスペースを作り、初回は手動実行して動作を確認してください。
以降は Terraform が作ったリリース構成（`compile_cron`）とワークフロー構成（`run_cron`）が
`daily` タグの付いたノードを実行します。

## エージェント側のクエリ

エージェントには **SQL を生成させず、固定クエリのツール**を持たせるのが安全です。

```sql
SELECT base.subject, base.predicate, base.object, base.text,
       base.source_url, base.observed_at, base.confidence, base.verified_by,
       distance
FROM VECTOR_SEARCH(
  (SELECT * FROM `<project>.knowledge.claims`
    WHERE status = 'active'
      AND confidence >= 0.7
      AND scope IN (@scope, 'global')),
  'embedding',
  (SELECT AI.EMBED(@q,
      connection_id => '<location>.<connection>',
      endpoint      => 'text-embedding-005') AS emb),
  'emb',
  top_k => 8,
  distance_type => 'COSINE');
```

- `maximum_bytes_billed` とクライアント側タイムアウトを必ず設定する
- LLM には **出典 URL・日付・confidence・verified_by を必ず添えて**渡す
- 矛盾する claim が両方ヒットしたら統合せず両方提示し、**判断保留を許可する**
- `VECTOR_SEARCH` の事前フィルタは論理ビューや一部のサブクエリでは使えないため、
  上記のようにベーステーブルへ直接 `WHERE` を書く

## 運用上の注意

### アクセス制御が Slack から引き継がれない

Slack でチャンネル単位に分離されていた情報は、BigQuery に集約した時点でフラットになります。
そこから作った claim を全社に配ると、**Slack 上では見えないはずの情報が LLM 経由で漏れます。**

この構成では `channel_allowlist.visibility` を claim まで伝播させてあります。配信時には

- `visibility` で絞る、または可視性別にデータセットを分ける
- `claims` に行レベルセキュリティを設定する
- DM とプライベートチャンネルはそもそも allowlist に入れない

のいずれかを必ず適用してください。あわせて、Slack には平文の認証情報が落ちているのが普通なので、
Sensitive Data Protection によるマスクを取り込み時に挟むことを推奨します。

### コスト

支配的なのは AI 関数の呼び出し（行数課金）です。`channel_allowlist` と
`stg.threads` の `HAVING` による足切りが、精度だけでなくコストにも直結します。
本流し前に `AI.COUNT_TOKENS` で見積もってください。

### 監視

`terraform/monitoring.tf` がログベース指標とアラートを作りますが、
**フィルタは初回デプロイ後に Logs Explorer で実際のログを見て調整してください。**
あわせて `ops.pipeline_health` を定期的に確認し、バックログの傾きを見てください。

## 拡張の余地

### 意味的な同義判定

`claims_verify.sqlx` の突合は正規化文字列の一致です。「15分」と「15 min」のような
意味的に同じで表現が違うケースは拾えません。精度が要る場合は `AI.GENERATE_BOOL` を挟めます。

```sql
AND AI.GENERATE_BOOL(
      CONCAT('次の2つは同じことを言っているか。A: ', M.object, ' / B: ', T.object),
      connection_id => '<location>.<connection>',
      endpoint      => '<model>').result
```

決定的で安く済むほうを既定にしてあるので、必要になってから入れてください。

### autonomous embedding generation

`claims_embeddings.sqlx` は、テーブル定義側で埋め込みを自動生成させれば不要になります。

```sql
text_embedding STRUCT<result ARRAY<FLOAT64>, status STRING>
  GENERATED ALWAYS AS (AI.EMBED(text, connection_id => '...', endpoint => '...'))
  STORED OPTIONS(asynchronous = TRUE)
```

執筆時点で Preview かつ既存テーブルへの列追加に未対応のため、この構成では GA の関数だけで
完結させています。GA になったら `claims_embeddings` ノードごと削除できます。

### 抽出前の足切り

コストが問題になったら、`claim_candidates` の `todo` に `AI.IF` による足切りを挟めます。
ただし LLM 呼び出しが 2 段になるため、現状は「該当が無ければ空配列を返す」よう
プロンプトで指示する 1 段構成にしています。

## 初回実行で確認すべきこと

1. `AI.GENERATE_TABLE` の `output_schema` に `ARRAY<STRUCT<...>>` が通るか
   （通らない場合は JSON 文字列で返させて `JSON_*` 関数でパースする形に変える）
2. `stg.messages` が想定どおりパースできているか（Slack イベントの封筒の形は取り込み側次第）
3. `claim_candidates.status` に `RESOURCE EXHAUSTED` が出ていないか。出るなら
   `extract_batch_size` を下げる
4. `ops.assert_claims` が通るか
