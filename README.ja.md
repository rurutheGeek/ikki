# ikki

アニメ・漫画・ゲーム・映画・ドラマ・本などを記録する、軽いセルフホストのトラッカーです。
少人数の仲間で、おたがいの評価とレビューを読み合うために作りました。

ikki は [Ryot](https://github.com/IgniteTechnologies/ryot) を Go で書き直したものです。
デザインと機能はそのまま引き継ぎ（フィットネスは除く）、SQLite を使う1つの小さなプログラムとして動きます。
待機中のメモリは数十 MB で、使っていない機能（取り込み・通知・連携）は裏で何も動きません。

[English](README.md)

## できること

- アニメ、漫画、ゲーム、映画、ドラマ、本、オーディオブック、ポッドキャスト、音楽、コミック、ビジュアルノベル
- AniList、MyAnimeList、MangaUpdates、IGDB、Giant Bomb、TMDB、TVDB、Open Library、Google Books、
  Hardcover、Audible、iTunes、Listen Notes、VNDB などから検索。手で作品を足すこともできます
- 話・章・巻・シーズンごとの進み具合と、開始日・完了日つきの履歴
- 評価は 5 段階・10 段階・100 点・3 段階の顔から、人ごとに選べます
- 公開レビューはサーバーの全員が読め、返信といいねができます。非公開のレビューも書けます
- 最近の動きと、仲間との評価の違いを並べる画面
- リスト（見たい、進行中、完了、所有、リマインダー、自分で作るもの）。ほかの人と一緒に編集できます
- 放送予定のカレンダー、統計、ジャンル・人物・シリーズの画面
- Ryot の JSON などから取り込み、すべてを Ryot と同じ形式で書き出し
- 新しい話・レビュー・リマインダーの通知（Discord、ntfy、Gotify、Telegram、メールなど）
- 連携：Kavita の読書の進み具合、Navidrome の再生、Jellyfin/Emby/Plex/Kodi からの Webhook、Radarr/Sonarr への送信
- OpenID Connect ログイン、API トークンと JSON API、読み取り専用の共有リンク
- 英語と日本語、ライト・ダークのテーマ、PWA としてインストール可能

## Docker で動かす

```yaml
services:
  ikki:
    image: ghcr.io/ruruthegeek/ikki:main
    ports: ["8000:8000"]
    volumes: ["./data:/data"]
    environment:
      IKKI_BASE_URL: http://localhost:8000
      IKKI_DEFAULT_LANGUAGE: ja
      # IKKI_TMDB_ACCESS_TOKEN: ...   # 映画とドラマを使うとき
```

http://localhost:8000 を開いて登録します。最初のアカウントが管理者になります。
そのあと `IKKI_DISABLE_SIGNUP=true` にして、仲間のアカウントは **設定 → ユーザー** から作ってください。

## ソースから作る

Go 1.27 以上（cgo は不要）：

```sh
go build -o ikki ./cmd/ikki
./ikki serve
```

## 説明書

- [設定](docs/configuration.md)：環境変数と取得元
- [連携](docs/integrations.md)：Kavita、Navidrome、Jellyfin、Plex、Radarr、Sonarr など（英語）
- [JSON API](docs/api.md)

バックアップは `ikki backup /path/to/file.db`（動いたままで安全に取れます）か、止めてからデータのフォルダを写します。

## ライセンス

Ryot と同じ GPL-3.0 です。アイコンは [Tabler Icons](https://tabler.io/icons)（MIT）を使っています。
