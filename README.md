# RAG Playground

RAG を段階的に理解するための小さな Go + PostgreSQL(pgvector) + Docker Compose サンプル集です。

## フォルダ

| フォルダ | 内容 |
|---|---|
| [`retrieve-only`](./retrieve-only) | AI なし。Markdown を pgvector に入れて検索する Retrieve 専用サンプル |
| [`full-rag-ollama`](./full-rag-ollama) | Ollama を使い、Retrieve → Augment → Generate まで行う full RAG サンプル |
| [`multi-source-retrieve`](./multi-source-retrieve) | AI なし。Slack / Notion / GitHub / ローカル Markdown を横断検索する Retrieve 専用サンプル(設計中) |

## 全体像

```mermaid
flowchart TD
  Q[ユーザー質問] --> R[Retrieve<br/>関連文書を検索]
  R --> A[Augment<br/>質問 + 検索結果をプロンプト化]
  A --> G[Generate<br/>LLM が回答]

  ROnly[retrieve-only] --> R
  Full[full-rag-ollama] --> R
  Full --> A
  Full --> G
```

## 使い分け

まず検索の仕組みだけ見たい場合:

```sh
cd retrieve-only
docker compose up -d --build search
docker compose run --rm load examples/markdown
curl 'http://localhost:8080/search?q=pgvector&limit=3'
```

RAG 全体の流れを見たい場合:

```sh
cd full-rag-ollama
docker compose up -d ollama
docker compose run --rm pull-models
docker compose up -d --build app
docker compose run --rm load examples/markdown
curl 'http://localhost:8080/answer?q=pgvector&limit=3'
```
