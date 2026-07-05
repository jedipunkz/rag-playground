# RAG Playground

RAG は Retrieval Augmented Generation の略です。回答を生成する前に、質問に近い文書チャンクを検索し、その内容をコンテキストとして利用します。

## 検索の流れ

Markdown ファイルを小さなチャンクに分割し、各チャンクをベクトルに変換します。この playground では外部 API を使わず、Go のハッシュベース埋め込みで pgvector の動きを学べるようにしています。

検索時はクエリも同じ方法でベクトル化し、PostgreSQL の pgvector 拡張で cosine 距離が近いチャンクを取り出します。

## Docker Compose

Compose には PostgreSQL、検索 API、インポート用コマンドの 3 つのサービスがあります。検索 API は HTTP で動き、curl から `/search?q=...` を呼び出せます。

## 学習のポイント

本番用途では OpenAI Embeddings や sentence-transformers などの埋め込みモデルを使うことが多いです。このサンプルは構成を理解するために小さく保っています。

