# Retrieve-only RAG Playground

Go、PostgreSQL + pgvector、Docker Compose で動かす学習用の小さな retrieve-only サンプルです。

外部の LLM API や埋め込み API は使いません。Go の中で決定的なハッシュベース埋め込みを作り、pgvector で類似チャンクを検索します。本番品質の意味検索ではなく、RAG の構成要素とデータの流れを学ぶための実装です。

このフォルダは Retrieve のみを扱います。Augment と Generate まで含む版は `../full-rag-ollama` を見てください。

## 構成

```mermaid
flowchart LR
  M[Markdown files] --> L[load command<br/>Go]
  L -->|chunk + embed| P[(PostgreSQL<br/>pgvector)]
  U[curl / browser] --> S[search app<br/>Go HTTP API]
  S -->|embed query + vector search| P
  P -->|top-k chunks| S
  S -->|JSON results| U
```

Docker Compose には次のサービスがあります。

- `postgres`: pgvector 拡張入り PostgreSQL
- `search`: curl で検索できる HTTP API
- `load`: Markdown をチャンク化して PostgreSQL に取り込むコマンド

## 起動

```sh
cd retrieve-only
docker compose up -d --build search
```

サンプル Markdown をインポートします。

```sh
docker compose run --rm load examples/markdown
```

`load` サービスはリポジトリルートを `/workspace` に読み取り専用でマウントします。`<PATH>` にはリポジトリ内の Markdown ファイルまたはディレクトリを指定してください。

## 検索

```sh
curl 'http://localhost:8080/search?q=pgvector&limit=3'
```

レスポンス例:

```json
{
  "query": "pgvector",
  "limit": 3,
  "results": [
    {
      "chunk_id": 1,
      "document_id": 1,
      "source_path": "examples/markdown/rag.md",
      "title": "RAG Playground",
      "heading": "検索の流れ",
      "chunk_index": 0,
      "score": 0.42,
      "content": "..."
    }
  ]
}
```

## Markdown インポート

単一ファイル:

```sh
docker compose run --rm load examples/markdown/rag.md
```

ディレクトリ配下の `.md` / `.markdown` をまとめてインポート:

```sh
docker compose run --rm load examples/markdown
```

同じ `source_path` を再インポートすると、既存ドキュメントを削除してから新しいチャンクを登録します。

## API

### `GET /healthz`

PostgreSQL への接続確認です。

```sh
curl 'http://localhost:8080/healthz'
```

### `GET /search?q=<query>&limit=<n>`

`q` は必須です。`limit` は省略時 `5`、最大 `20` です。

```sh
curl 'http://localhost:8080/search?q=RAG'
```

## ポート

Compose 内の `postgres` はホストに公開していません。既存のローカル PostgreSQL が `5432` を使っていても衝突しないようにするためです。

ホストに公開されるのは検索 API の `8080` だけです。

## データベース

アプリ起動時とインポート時に、必要なテーブルとインデックスを作成します。

- `documents`: Markdown ファイル単位のメタデータ
- `chunks`: 検索対象チャンク、本文、`vector(384)` の埋め込み
- `chunks_embedding_hnsw_idx`: cosine 距離検索用 HNSW インデックス

データを消して最初から試す場合:

```sh
docker compose down -v
```
