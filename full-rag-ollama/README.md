# Full RAG with Ollama

Go、PostgreSQL + pgvector、Ollama、Docker Compose で動かす学習用の full RAG サンプルです。

この版では次の流れをすべて実装します。

```text
ユーザー質問
  ↓
RAG システムが検索
  ↓
RAG システムが「質問 + 検索結果」をプロンプト化
  ↓
RAG システムが Ollama API に渡す
  ↓
LLM が回答
```

## 構成

```mermaid
flowchart LR
  M[Markdown files] --> L[load command<br/>Go]
  L -->|embed chunks| O[Ollama<br/>all-minilm]
  L -->|save chunks + vectors| P[(PostgreSQL<br/>pgvector)]

  U[curl / browser] --> A[app<br/>Go HTTP API]
  A -->|embed query| O
  A -->|Retrieve| P
  P -->|top-k chunks| A
  A -->|Augment<br/>build prompt| A
  A -->|Generate<br/>prompt| G[Ollama<br/>llama3.2]
  G -->|answer| A
  A -->|JSON answer + sources| U
```

Docker Compose には次のサービスがあります。

- `postgres`: pgvector 拡張入り PostgreSQL
- `ollama`: ローカル LLM / embedding API
- `pull-models`: `all-minilm` と `llama3.2` を取得する one-shot コマンド
- `app`: `/search`、`/prompt`、`/answer` を提供する HTTP API
- `load`: Markdown をチャンク化し、Ollama embedding で PostgreSQL に取り込むコマンド

## 起動

最初に Ollama モデルを取得します。

```sh
docker compose up -d ollama
docker compose run --rm pull-models
```

アプリと PostgreSQL を起動します。

```sh
docker compose up -d --build app
```

サンプル Markdown をインポートします。

```sh
docker compose run --rm load examples/markdown
```

## 1. Retrieve

検索だけを確認します。

```sh
curl 'http://localhost:8080/search?q=pgvector&limit=3'
```

## 2. Augment

検索結果がどのようなプロンプトに詰められるか確認します。

```sh
curl 'http://localhost:8080/prompt?q=pgvector&limit=3'
```

## 3. Generate

検索結果を根拠に Ollama の LLM が回答します。

```sh
curl 'http://localhost:8080/answer?q=pgvector%20%E3%81%A8%20RAG%20%E3%81%AE%E9%96%A2%E4%BF%82%E3%82%92%E8%AA%AC%E6%98%8E%E3%81%97%E3%81%A6&limit=3'
```

デバッグ用に、LLM へ渡したプロンプトも返す場合:

```sh
curl 'http://localhost:8080/answer?q=pgvector&limit=3&debug=1'
```

## API

### `GET /healthz`

PostgreSQL と Ollama への接続確認です。

```sh
curl 'http://localhost:8080/healthz'
```

### `GET /search?q=<query>&limit=<n>`

Retrieve のみを行います。`q` は必須です。`limit` は省略時 `5`、最大 `20` です。

### `GET /prompt?q=<query>&limit=<n>`

Retrieve + Augment を行い、LLM に渡すプロンプトを返します。LLM は呼びません。

### `GET /answer?q=<query>&limit=<n>`

Retrieve + Augment + Generate を行い、回答と根拠チャンクを返します。

## Markdown インポート

単一ファイル:

```sh
docker compose run --rm load examples/markdown/rag.md
```

ディレクトリ配下の `.md` / `.markdown` をまとめてインポート:

```sh
docker compose run --rm load examples/markdown
```

## モデル

デフォルトでは次を使います。

- embedding: `all-minilm`
- generation: `llama3.2`

`all-minilm` の embedding 次元に合わせて、DB スキーマは `vector(384)` です。別の embedding model に変える場合は、`internal/rag/embed.go` の `EmbeddingDimensions` と DB スキーマを合わせてください。

## データを消す

```sh
docker compose down -v
```
