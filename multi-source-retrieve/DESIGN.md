# multi-source-retrieve 設計メモ

Slack / Notion / GitHub / ローカル Markdown を同じインデックスに取り込み、**LLM を使わずに Retrieve だけ**を行う検索環境の設計です。まだ実装はしていません。このドキュメントは実現可能性の検討と設計案です。

- 既存の [`../retrieve-only`](../retrieve-only) : 単一ソース(ローカル Markdown)の最小構成
- 既存の [`../full-rag-ollama`](../full-rag-ollama) : Retrieve → Augment → Generate
- 本ディレクトリ : **Retrieve のみのまま、Load を複数ソースに広げる**

## 1. 結論

実現可能です。ただし `retrieve-only` をそのまま拡張するのではなく、次の 3 点を作り直す必要があります。

| 論点 | retrieve-only の前提 | 必要な変更 |
|---|---|---|
| ドキュメントの同一性 | `source_path`(ファイルパス)が一意キー | `(source_type, source_id)` の複合キーに置き換える |
| 入力 | `os.ReadFile` + ディレクトリ walk | コネクタ interface を挟み、SaaS API とファイルを同列に扱う |
| 検索 | 全チャンクから top-k | `source_type` などのメタデータで絞り込めるようにする |

埋め込み(`Embed`)、チャンク分割、pgvector の検索クエリは**ほぼそのまま流用できます**。つまり「RAG の Retrieve 部分」は変えずに、Load 部分だけを拡張する構成になります。これは記事で書かれていた「アプリケーション側が検索実行とデータ整形を担当する」という主張とも一貫します。

そして最大の設計課題は技術ではなく**再現性**です。読者が Slack ワークスペース・Notion インテグレーション・GitHub トークンを全部用意しないと動かないサンプルは、学習用として成立しません。そのため後述の「fixture モード」を設計の中心に置きます。

## 2. 全体アーキテクチャ

```mermaid
flowchart LR
  subgraph SRC[入力ソース]
    F[ローカル .md]
    G[GitHub の .md]
    S[Slack スレッド]
    N[Notion ページ]
  end

  F --> FC[file connector]
  G --> GC[github connector]
  S --> SC[slack connector]
  N --> NC[notion connector]

  FC --> R
  GC --> R
  SC --> R
  NC --> R

  R[RawDocument<br/>共通中間表現] --> P[normalize → chunk → embed]
  P --> DB[(PostgreSQL<br/>pgvector)]

  U[curl / browser] --> API[search API<br/>Go HTTP]
  API -->|embed query + filter + vector search| DB
  DB -->|top-k chunks + 出典 URL| API
```

ポイントは、**コネクタの出力を `RawDocument` という 1 種類の構造体に寄せる**ことです。ここから先(チャンク分割・埋め込み・保存・検索)はソースを一切意識しません。ソースを増やす作業が「コネクタを 1 つ書く」だけになります。

## 3. データモデル

`retrieve-only` のスキーマに、出典を表現するための列を足します。

```sql
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE documents (
  id                BIGSERIAL PRIMARY KEY,
  source_type       TEXT NOT NULL,        -- 'file' | 'github' | 'slack' | 'notion'
  source_id         TEXT NOT NULL,        -- ソース内で安定した一意 ID
  title             TEXT NOT NULL,
  url               TEXT NOT NULL DEFAULT '',   -- 元データへのパーマリンク
  author            TEXT NOT NULL DEFAULT '',
  metadata          JSONB NOT NULL DEFAULT '{}',
  content_hash      TEXT NOT NULL,        -- 差分判定に使う
  source_updated_at TIMESTAMPTZ,          -- ソース側の最終更新
  ingested_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (source_type, source_id)
);

CREATE TABLE chunks (
  id           BIGSERIAL PRIMARY KEY,
  document_id  BIGINT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
  source_type  TEXT NOT NULL,             -- 絞り込み高速化のため非正規化
  chunk_index  INTEGER NOT NULL,
  heading      TEXT NOT NULL DEFAULT '',
  content      TEXT NOT NULL,
  token_count  INTEGER NOT NULL,
  embedding    vector(384) NOT NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (document_id, chunk_index)
);

CREATE INDEX chunks_embedding_hnsw_idx ON chunks USING hnsw (embedding vector_cosine_ops);
CREATE INDEX chunks_source_type_idx    ON chunks (source_type);
CREATE INDEX documents_metadata_idx    ON documents USING gin (metadata jsonb_path_ops);
```

### `source_id` の決め方

再取り込みしたときに「同じドキュメント」と判定できることが唯一の要件です。

| source_type | source_id | url |
|---|---|---|
| `file` | 起点ディレクトリからの相対パス | (なし) |
| `github` | `owner/repo@ref:path/to/doc.md` | `https://github.com/owner/repo/blob/<ref>/<path>` |
| `slack` | `<team_id>:<channel_id>:<thread_ts>` | `https://<workspace>.slack.com/archives/<channel_id>/p<ts>` |
| `notion` | ページ ID (UUID) | Notion API が返す `page.url` |

### `metadata` に入れるもの

検索時の絞り込みと、結果表示の文脈に使います。

```jsonc
// slack
{ "channel_id": "C0123", "channel_name": "dev", "reply_count": 7, "participants": ["alice", "bob"] }
// github
{ "owner": "jedipunkz", "repo": "rag-playground", "ref": "main", "path": "README.md", "blob_sha": "..." }
// notion
{ "page_id": "...", "parent_type": "database_id", "database_id": "...", "properties": { "Status": "Done" } }
```

## 4. コネクタ設計

### 4.1 共通インターフェース

```go
package source

// RawDocument はコネクタが出力する共通中間表現。
// この時点で本文は Markdown 相当のプレーンテキストに正規化済み。
type RawDocument struct {
	SourceType string
	SourceID   string
	Title      string
	URL        string
	Author     string
	Body       string
	Metadata   map[string]any
	UpdatedAt  time.Time
}

type Connector interface {
	// Name は source_type を返す。
	Name() string
	// Load は取得したドキュメントを 1 件ずつ emit に渡す。
	// 大きなソースでも全件をメモリに載せないためのストリーミング形式。
	Load(ctx context.Context, emit func(RawDocument) error) error
}
```

`emit` コールバック形式にしているのは、Slack のように件数が読めないソースで全件をメモリに持ちたくないためです。Go 1.26 なので `iter.Seq2[RawDocument, error]` でも書けますが、エラー処理の流れが素直なコールバック形式を採ります。

取り込み側はソースごとの分岐を一切持ちません。

```go
func Ingest(ctx context.Context, db *sql.DB, c source.Connector) error {
	return c.Load(ctx, func(raw source.RawDocument) error {
		if unchanged, err := rag.IsUnchanged(ctx, db, raw); err != nil || unchanged {
			return err // 差分がなければ再チャンク・再埋め込みをスキップ
		}
		doc := rag.BuildDocument(raw)   // chunk + embed
		_, err := rag.SaveDocument(ctx, db, doc)
		return err
	})
}
```

### 4.2 動作モード: `api` と `fixture`

**この設計の肝です。** 各コネクタは 2 つのバックエンドを持ちます。

- `fixture` : `examples/fixtures/<source>/*.json` に置いた**保存済み API レスポンス**を読む。トークン不要・ネットワーク不要。
- `api` : 実際の SaaS API を叩く。環境変数でトークンを渡したときだけ有効。

これにより次が成立します。

1. `git clone` 直後に `docker compose run --rm load all` で全ソースのデモが動く
2. 正規化処理(Slack mrkdwn → テキスト、Notion blocks → Markdown)を**ネットワークなしで単体テストできる**
3. API のレスポンス形が学習者から見える(fixture がそのままドキュメントになる)

fixture は実 API の生レスポンスと同じ JSON 構造にします。`api` モードは「HTTP で取ってきた JSON を fixture と同じパーサに渡す」だけにして、パース経路を 1 本に保ちます。

```
        ┌─ api モード ─── HTTP GET ──┐
        │                            ├→ 同じ parser → RawDocument
        └─ fixture モード ── 読込 ───┘
```

### 4.3 file コネクタ

`retrieve-only/cmd/load/main.go` のディレクトリ walk をほぼそのまま移植します。`.md` / `.markdown` を対象、`.git` / `node_modules` / `vendor` を除外。`source_id` は起点ディレクトリからの相対パス。

### 4.4 github コネクタ

`.md` ファイルの取得方法は 2 案あります。

| 案 | 取得方法 | 長所 | 短所 |
|---|---|---|---|
| A: clone | `git clone --depth 1` してから file コネクタと同じ walk | 実装がほぼゼロ、大量ファイルに強い、レート制限なし | git バイナリが必要、ディスクを食う |
| B: API | `GET /repos/{o}/{r}/git/trees/{ref}?recursive=1` → `.md` のみ `raw.githubusercontent.com` から取得 | クローン不要、blob SHA で差分判定できる、Slack/Notion と実装が揃う | レート制限(認証時 5,000 req/h)、tree API は 100,000 エントリ / 7MB で truncate される |

**案 B を採用**します。理由は 2 つあります。

- **差分同期がきれいに書ける。** tree API のレスポンスに各ファイルの blob SHA が入っているため、`documents.content_hash` に blob SHA を入れておけば、**本文を 1 バイトも取得せずに**変更のないファイルをスキップできます。
- Slack / Notion と同じ「API を叩いて JSON をパースする」形になり、fixture モードも同じ仕組みで書けます。

パブリックリポジトリなら未認証(60 req/h)でも動きますが、実用上は `GITHUB_TOKEN` を推奨します。取り込み対象は include / exclude の glob で指定します(例: `docs/**/*.md`)。

### 4.5 slack コネクタ

**ドキュメントの単位をスレッドにする**のが設計判断の中心です。

- メッセージ 1 件 = 短すぎて文脈が失われる(「それで大丈夫です」だけのチャンクが大量に生まれる)
- チャンネル全体 = 話題が混ざりすぎて検索単位として粗い
- **スレッド(親メッセージ + 返信)= 1 つの話題に対応する自然な単位**

スレッドになっていない単発メッセージは、`thread_ts` を持たないので親メッセージ 1 件のスレッドとして扱います。ただし極端に短いものはノイズになるため、最低文字数のしきい値で切り捨てます。

取得の流れ:

```
conversations.list      → 対象チャンネル一覧(または設定で明示指定)
  └ conversations.history (cursor ページング) → 親メッセージ群
      └ conversations.replies                → thread_ts ごとの返信
users.list              → user_id → 表示名 の解決キャッシュ
```

**Slack mrkdwn は Markdown ではない**ので、正規化が必要です。ここがコネクタの実装量の大半を占めます。

| 元 | 変換後 |
|---|---|
| `<@U01234>` | `@alice`(users.list のキャッシュで解決) |
| `<#C01234\|dev>` | `#dev` |
| `<https://example.com\|リンク>` | `リンク (https://example.com)` |
| `&amp;` `&lt;` `&gt;` | `&` `<` `>` |
| `*bold*` `_italic_` | Markdown の `**bold**` `*italic*` |
| `` ```code``` `` | そのまま(コードブロックは検索価値が高いので残す) |

注意点:

- **レート制限が厳しい。** 特に `conversations.history` / `conversations.replies` は近年、新規アプリに対して大幅に制限されています(1 分あたり 1 リクエスト・15 件程度)。**実装前に公式ドキュメントで現行の Tier を必ず確認してください。** 429 では `Retry-After` ヘッダに従ってバックオフします。既存アプリと新規アプリで挙動が違うため、ここは想定を固定できません。
- **スコープ**: bot token (`xoxb-`) に `channels:history`, `channels:read`, `users:read`。プライベートチャンネルを含めるなら `groups:history` も。
- **取り込み範囲は明示指定を既定にします。** 「全チャンネルを自動で舐める」設計にはしません。検索インデックスは事実上その内容を全員に公開するため、どのチャンネルを入れるかは人間が決めるべきです。DM (`im`) は対象外。
- 差分取得は `conversations.history` の `oldest` パラメータにチャンネルごとの前回最終 `ts` を渡します。

### 4.6 notion コネクタ

```
POST /v1/search  (filter: object=page)  または  POST /v1/databases/{id}/query
  └ GET /v1/blocks/{page_id}/children      → ブロック配列(ページング)
      └ has_children なブロックを再帰取得   → 深さ上限を設ける
```

- インテグレーショントークンが必要で、かつ**対象ページを明示的にインテグレーションへ共有していないと 404** になります。ここは読者が最も詰まる箇所なので README に手順を書きます。
- `Notion-Version` ヘッダでバージョンを固定します。ブロック構造や data source 周りは API バージョンで挙動が変わるため、**実装時点の最新安定版を確認して固定**します。
- レート制限は平均 3 req/s 程度。ページ数 × ブロック取得の再帰でリクエスト数が膨らみやすいので、ページ間にウェイトを入れます。

ブロック → Markdown 変換の対応表(最低限):

| block type | 変換 |
|---|---|
| `paragraph` | そのまま段落 |
| `heading_1/2/3` | `#` / `##` / `###` |
| `bulleted_list_item` | `- ` |
| `numbered_list_item` | `1. ` |
| `to_do` | `- [ ]` / `- [x]` |
| `code` | コードフェンス(language 付き) |
| `quote` | `> ` |
| `callout` | `> ` + アイコン絵文字 |
| `table` / `table_row` | パイプ表 |
| `child_page` | 別ドキュメントとして再帰的に取り込む |
| `image` / `file` | キャプションのみ本文へ |

`rich_text` 配列は annotation(bold/code/link)を Markdown に落としつつ、`plain_text` の連結で本文を組み立てます。

## 5. チャンク分割

`retrieve-only/internal/rag/markdown.go` の見出し単位分割 + 1200 文字 / 160 文字オーバーラップをベースに、ソースごとにパラメータを変えます。

| source_type | 方針 |
|---|---|
| `file` / `github` | 現行どおり。見出しでセクション化 → 長ければ分割 |
| `notion` | 同上(heading ブロックが見出しに対応する) |
| `slack` | **分割しない。** スレッド全体で 1 チャンク。ただし上限を超えたら分割する |

Slack を分割しないのは、スレッドが既に「1 話題」の単位になっているためです。ここで機械的に 1200 文字で切ると会話の流れが壊れます。

## 6. 検索

### 6.1 API

```
GET /healthz
GET /sources                          -- 取り込み済みソースと件数(デモ・確認用)
GET /search?q=<query>
           &limit=<n>                 -- 既定 5 / 最大 20
           &source=slack,github       -- source_type で絞り込み
           &since=2025-01-01          -- source_updated_at で絞り込み
```

レスポンスは `retrieve-only` の形に `source_type` / `url` / `metadata` を足したものです。

```json
{
  "query": "pgvector のインデックス",
  "limit": 3,
  "results": [
    {
      "chunk_id": 42,
      "source_type": "slack",
      "source_id": "T01:C0123:1712345678.000100",
      "title": "pgvector の HNSW どう設定してる?",
      "url": "https://example.slack.com/archives/C0123/p1712345678000100",
      "heading": "",
      "score": 0.51,
      "content": "@alice ef_search は既定の 40 だと絞り込み時に足りないことがある...",
      "metadata": { "channel_name": "dev", "reply_count": 7 }
    }
  ]
}
```

### 6.2 絞り込み付きベクトル検索の落とし穴

これは実装前に必ず認識しておくべき点です。

```sql
SELECT ... FROM chunks
WHERE source_type = 'slack'
ORDER BY embedding <=> $1::vector
LIMIT 5;
```

HNSW インデックスは近傍を `hnsw.ef_search`(既定 40)件たどってから `WHERE` を適用します。そのため **`slack` のチャンクが全体のごく一部だと、候補 40 件が全部他ソースで埋まり、結果が 5 件に満たない**ことが起こります。対処は 3 つあります。

1. `SET hnsw.iterative_scan = relaxed_order`(pgvector 0.8.0 以降)— 足りなければインデックスを追加スキャンする
2. `SET hnsw.ef_search = 200` のように候補数を増やす
3. ソースごとの部分インデックス(`WHERE source_type = 'slack'`)を張る

学習用としては **1 を既定にしつつ、この挙動自体を README で説明する**のが良いと考えます。「複数ソースを 1 インデックスに混ぜると何が起きるか」は、まさにこのディレクトリで示したい内容だからです。

### 6.3 ハイブリッド検索(将来)

現行の `Embed` はトークンをハッシュして符号付きで足し込む方式で、**意味理解はせず語の一致度を見ています**(日本語は 1〜3 文字の n-gram に分解されます)。つまり実質的に語彙ベースの検索です。

複数ソースになると、この弱点が目立ちます。Slack の口語(「あれって結局どうなった?」)と GitHub の技術文書は語彙が重ならないためです。そこで PostgreSQL の全文検索と組み合わせた RRF(Reciprocal Rank Fusion)を将来の拡張として置きます。

```sql
-- ベクトル検索の順位と全文検索の順位を 1/(k + rank) で合成する
WITH vec AS (
  SELECT id, row_number() OVER (ORDER BY embedding <=> $1::vector) AS rank
  FROM chunks ORDER BY embedding <=> $1::vector LIMIT 50
), lex AS (
  SELECT id, row_number() OVER (ORDER BY ts_rank_cd(content_tsv, q) DESC) AS rank
  FROM chunks, plainto_tsquery($2) q WHERE content_tsv @@ q LIMIT 50
)
SELECT id, sum(1.0 / (60 + rank)) AS score
FROM (SELECT * FROM vec UNION ALL SELECT * FROM lex) u
GROUP BY id ORDER BY score DESC LIMIT $3;
```

ただし**日本語は標準の `to_tsvector` では分かち書きされません**。`pg_bigm` や `pgroonga` の導入が必要になり、Docker イメージも `pgvector/pgvector` そのままでは済みません。スコープが一段大きくなるため、Phase 4 に置きます。

## 7. 同期戦略

### 差分更新

`documents.content_hash` を突き合わせ、一致したら**チャンク分割も埋め込みもスキップ**します。

- `file` / `notion` : 本文の SHA-256
- `github` : tree API が返す blob SHA(本文取得前に判定できる)
- `slack` : スレッドの最終 `ts` + 返信数

`retrieve-only` は毎回 `DELETE` → `INSERT` していますが、複数ソースでは無駄が大きいため変更します。

### 削除の反映

ソース側で消えたドキュメントがインデックスに残り続ける問題があります。

```
1. 実行開始時に sync_run_id を発行
2. 見たドキュメントに last_seen_run を記録
3. フルスキャン完了後、その source_type で last_seen_run が古いものを削除
```

差分同期(`--since` 指定など)のときは**この削除を実行しません**。見ていないだけのドキュメントを消してしまうためです。この区別は実装で間違えやすいので、CLI のフラグを分けます。

## 8. ディレクトリ構成

```
multi-source-retrieve/
├── README.md
├── DESIGN.md                  <- このファイル
├── docker-compose.yml
├── Dockerfile
├── .env.example
├── go.mod
├── go.sum
├── sources.example.json       -- 取り込み対象の定義
├── cmd/
│   ├── load/main.go
│   └── search/main.go
├── internal/
│   ├── rag/                   -- retrieve-only から流用する中核
│   │   ├── embed.go
│   │   ├── chunk.go
│   │   ├── document.go
│   │   └── store.go
│   ├── source/
│   │   ├── source.go          -- Connector interface / RawDocument
│   │   ├── file/
│   │   ├── github/
│   │   ├── slack/             -- client.go, mrkdwn.go, thread.go
│   │   └── notion/            -- client.go, blocks.go
│   └── config/
└── examples/
    ├── markdown/
    └── fixtures/
        ├── slack/{conversations_history,conversations_replies,users_list}.json
        ├── notion/{search,blocks_children}.json
        └── github/{tree,raw}.json
```

### 依存関係

**`lib/pq` 以外の依存を増やさない**方針を維持します。`slack-go` / `go-github` / Notion SDK は使わず、`net/http` + `encoding/json` で書きます。

- 長所: API の呼び出しが読者から見える(記事の趣旨と一致する)。SDK のバージョン追従が不要
- 短所: ページング・リトライ・レート制限を自前で書く必要がある

設定ファイルは YAML ではなく **JSON** にします(標準ライブラリだけで済むため)。

```jsonc
// sources.example.json
{
  "github": [
    { "owner": "jedipunkz", "repo": "rag-playground", "ref": "main", "include": ["**/*.md"] }
  ],
  "slack": [
    { "channel_id": "C0123456", "days": 90 }
  ],
  "notion": [
    { "root_page_id": "xxxxxxxxxxxx" }
  ],
  "file": [
    { "path": "examples/markdown" }
  ]
}
```

### CLI

```sh
# fixture モード(既定・トークン不要)
docker compose run --rm load all

# 個別ソース
docker compose run --rm load file examples/markdown
docker compose run --rm load github --config sources.json
docker compose run --rm load slack  --config sources.json --mode api
docker compose run --rm load notion --config sources.json --mode api --full
```

`--full` を付けたときだけ、7 節の削除処理が動きます。

## 9. 認証情報の扱い

```sh
# .env.example
GITHUB_TOKEN=
SLACK_BOT_TOKEN=
NOTION_TOKEN=
NOTION_VERSION=2022-06-28
```

- `.env` は `.gitignore` に入れ、compose の `env_file` で渡します
- トークンはログに出しません。エラーメッセージに HTTP レスポンスボディを含める際もヘッダは出しません
- **取り込んだ本文そのものが機密になり得る**点に注意が必要です。Slack や Notion には API キーや顧客名が平文で書かれていることがあります。`RawDocument` を保存する直前にフックを 1 箇所用意し、正規表現によるマスクを差し込めるようにしておきます(既定は無効)

## 10. テスト戦略

fixture 方式のおかげで、ネットワークなしで実質的な部分をテストできます。

| 対象 | 方法 |
|---|---|
| Slack mrkdwn 正規化 | テーブルドリブンテスト |
| Notion ブロック → Markdown | fixture JSON → 期待 Markdown |
| GitHub tree のフィルタ | glob マッチのテーブルドリブン |
| API クライアントのページング | `httptest.Server` で cursor 付きレスポンスを返す |
| チャンク分割 / 埋め込み | 既存 `retrieve-only` のテストを流用 |
| 保存・検索 | pgvector 必須。`docker compose` 前提の統合テストとして分離 |

## 11. 実装フェーズ

| Phase | 内容 | 検証 |
|---|---|---|
| 0 | 骨組み + 新スキーマ + file コネクタ + フィルタ付き検索 | `retrieve-only` と同じ結果が出る |
| 1 | github コネクタ(fixture → api) | 実リポジトリの `.md` が引ける |
| 2 | slack コネクタ(スレッド単位 + mrkdwn 正規化) | fixture で完結、api は任意 |
| 3 | notion コネクタ(ブロック再帰) | 同上 |
| 4 | 差分同期 + 削除反映 + ハイブリッド検索 | 2 回流しても重複しない |

Phase 0〜1 だけでも「複数ソースを 1 つのインデックスに混ぜる」という主題は成立します。Phase 2 以降は独立して足せます。

## 12. 割り切りと既知の限界

正直に書いておきます。

- **意味検索ではありません。** ハッシュ埋め込みは語の一致度を見ているだけです。複数ソースになるとこの弱点が一層目立ちます(Slack の口語と技術文書は語彙が重ならない)。これは意図的な割り切りで、実用には埋め込みモデルの導入が必要です
- **権限(ACL)を持ちません。** 取り込んだ内容は、検索 API を叩ける全員に見えます。実運用ではユーザーごとのフィルタが必須です
- **ソース間のランキング公平性は未解決です。** 長い GitHub ドキュメントと短い Slack スレッドを同じスコアで比べています。正規化やソースごとの重み付けは検討していません
- **リランキングなし**、クエリ拡張なし
- **Slack / Notion の API 仕様は変化が速い**ため、fixture が実 API と乖離する可能性があります

## 13. 未決事項

実装前に決めたい点です。

1. **ディレクトリ名** — `multi-source-retrieve` で良いか(`retrieve-only-multisource` なども可)
2. **Slack のスレッド単位** — 上記の判断で良いか。「チャンネル + 日付」単位という選択肢もあります
3. **GitHub の取得方法** — 案 B(API)を推していますが、`git clone` の方が簡単ではあります
4. **スコープ** — Phase 0〜1 まで実装して一度形にするか、Phase 3 まで一気に作るか
5. **ハイブリッド検索** — 日本語全文検索(`pg_bigm` / `pgroonga`)まで踏み込むか。踏み込むと Docker イメージの自前ビルドが必要になります
