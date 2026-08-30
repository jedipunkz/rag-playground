# multi-source-retrieve (設計中)

Slack / Notion / GitHub / ローカル Markdown を 1 つの pgvector インデックスに取り込み、**LLM なしの Retrieve のみ**で横断検索する構成です。

**現在は設計段階で、実装はまだありません。** 設計内容は [DESIGN.md](./DESIGN.md) を参照してください。

- [`../retrieve-only`](../retrieve-only) : ローカル Markdown だけの最小構成
- [`../full-rag-ollama`](../full-rag-ollama) : Retrieve → Augment → Generate
- 本ディレクトリ : Retrieve のみのまま、**Load を複数ソースへ広げる**

```mermaid
flowchart LR
  F[ローカル .md] --> R
  G[GitHub の .md] --> R
  S[Slack スレッド] --> R
  N[Notion ページ] --> R
  R[共通中間表現<br/>RawDocument] --> P[chunk + embed]
  P --> DB[(PostgreSQL<br/>pgvector)]
  U[curl] --> API[search API] --> DB
```
