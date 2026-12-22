# ikki 設計

ikki は [Ryot](https://github.com/IgnisDa/ryot) を元にした、軽いセルフホストのメディア記録サービス。
Ryot のデザインと機能を流用し、PostgreSQL と Node をなくして Go の実行ファイル1つと SQLite 1ファイルで動かす。
ライセンスは Ryot と同じ GPL-3.0。

## 目標

- 何もしていないときのメモリ 30MB 以下。2〜数人で使っても 50MB 以下。
- 使わない機能はメモリも CPU も使わない（設定していない連携・定期処理は起動しない）。
- 同じサーバーの他の人の公開レビューが作品ページで見える（Ryot と同じ）。
- 配布物はコンテナイメージ1つ（静的リンクの Go バイナリ）。データは `/data/ikki.db` だけ。

## 扱わないもの

- フィットネス（筋トレ・体重）。Ryot にはあるが ikki はメディアだけを扱う。
- Ryot の GraphQL API との互換。ikki は自分の REST API を持つ。

## 技術

| 層 | 選んだもの | 理由 |
|---|---|---|
| 言語 | Go | 1バイナリ・省メモリ |
| DB | SQLite（modernc.org/sqlite、cgo なし） | サーバー不要。WAL で動かしたままバックアップできる |
| 画面 | html/template をサーバーで描画 + 小さな app.js | Node もビルドも不要 |
| 見た目 | Ryot（Mantine）に似せた自前 CSS | Ryot の画面構成を流用 |
| パスワード | argon2id | |
| ログイン | ローカル + OIDC | |
| 多言語 | 日本語・英語（埋め込みの辞書） | |

## 種類と取得元

Ryot と同じ。取得元は鍵（API キー）が設定されているものだけ有効になる。

| 種類 | 取得元 |
|---|---|
| アニメ | AniList, MyAnimeList |
| 漫画 | AniList, MyAnimeList, MangaUpdates |
| ゲーム | IGDB, GiantBomb |
| 映画・ドラマ | TMDB, TVDB |
| 本 | OpenLibrary, Google Books, Hardcover |
| オーディオブック | Audible |
| ポッドキャスト | iTunes, ListenNotes |
| 音楽 | MusicBrainz, Spotify, YouTube Music |
| コミック | Metron |
| ビジュアルノベル | VNDB |
| すべて | 手入力（custom） |

作品の情報は検索したときと作品を開いたときに取りに行き、SQLite に保存する。画像は保存せず取得元の URL を使う。

## データ

Ryot の表の考え方をそのまま使う。

- `user`：ユーザー。`lot` は admin / normal。設定は JSON（評価の段階など）。
- `session`：ログイン中の端末。
- `metadata`：作品。`lot`（種類）、`source`（取得元）、`identifier`（取得元での ID）。種類ごとの情報は `specifics` の JSON に入れる。
- `metadata_group`：シリーズ。`person`：人物・会社。`genre`：ジャンル。
- `seen`：見た・読んだ・遊んだ記録。状態は in_progress / on_a_hold / dropped / completed。進み具合（%）、開始日・終了日、話数・巻数など。
- `review`：評価。点数は 0〜100 で持ち、表示はユーザーごとの設定（星5・10点・100点・顔3段階）で換算する。本文、ネタバレ、公開・非公開。
- `review_comment`：レビューへの返信。
- `collection` / `collection_entity`：リスト。既定のリスト（ウォッチリスト、進行中、完了、監視中、所持、リマインダー）は Ryot と同じ。共同編集者を持てる。
- `integration`、`notification_platform`、`import_report`、`access_link`、`calendar_event`：後半の機能で使う。

## 画面（Ryot と同じ構成）

- ダッシュボード：進行中、今後の予定、みんなの最近の評価、まとめの数字
- 種類ごとの一覧（自分の記録）と検索
- 作品ページ：情報、自分の記録、全員の公開レビュー、リスト追加
- リスト、ジャンル、人物、シリーズ
- 統計、カレンダー
- 設定：個人設定、連携、通知、取り込みと書き出し、共有、ユーザー管理

## 動かし方

設定はすべて環境変数（`IKKI_` から始まる）。`docs/configuration.md` に一覧を置く。

## 作る順番

1. 土台：設定、DB とマイグレーション、ユーザーとログイン、画面の骨組み、多言語
2. 作品：取得元の共通の形、AniList・IGDB・手入力、検索、作品ページ
3. 記録と評価：進み具合、レビュー、返信、リスト、ダッシュボード
4. 残りの取得元
5. 取り込み、書き出し、連携、通知、カレンダー、統計、共有、OIDC、PWA、API
6. メモリ測定、公開、自分のサーバーへの導入
