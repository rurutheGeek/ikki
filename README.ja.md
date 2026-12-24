<p align="center">
  <img src="internal/web/static/icon.svg" width="88" alt="">
</p>

<h1 align="center">ikki</h1>

<p align="center">
  アニメ・漫画・ゲーム・映画・本などを記録する、軽いセルフホストのトラッカー。<br>
  少人数の仲間で、おたがいの評価とレビューを読み合うために作りました。
</p>

<p align="center">
  <a href="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml"><img src="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/rurutheGeek/ikki" alt="ライセンス：GPL-3.0"></a>
  <a href="https://github.com/rurutheGeek/ikki/pkgs/container/ikki"><img src="https://img.shields.io/badge/image-ghcr.io-blue?logo=docker&logoColor=white" alt="コンテナイメージ"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/rurutheGeek/ikki" alt="Go の版">
</p>

<p align="center">
  <a href="#すぐに試す">すぐに試す</a> ·
  <a href="#できること">できること</a> ·
  <a href="docs/configuration.md">設定</a> ·
  <a href="docs/integrations.md">連携</a> ·
  <a href="docs/api.md">API</a> ·
  <a href="README.md">English</a>
</p>

<p align="center">
  <img src="docs/images/item-dark-ja.png" alt="作品のページ（ダーク）" width="860">
</p>

## ikki とは

[Ryot](https://github.com/IgnisDa/ryot) を Go で書き直したものです。Ryot のデザインと機能
（フィットネスは除く）と書き出しの形式はそのまま引き継ぎ、数人で使う家のサーバー向けに軽くしました。

|  | ikki |
| --- | --- |
| 動かし方 | 1つのプログラム、または 8 MB（圧縮時）のコンテナイメージ |
| データベース | 1つのファイルの SQLite。PostgreSQL は要らない |
| メモリ | 待機中 約 14 MiB（[他のサービスとの比較](#メモリの比較)） |
| 使わない機能 | 取り込み・通知・連携は、設定するまで裏で何も動かない |
| Ryot からの移行 | Ryot の書き出し（JSON）をそのまま取り込める。同じ形式で書き出せる |

### メモリの比較

| サービス | コンテナの内訳 | 待機中のメモリ |
| --- | --- | ---: |
| **ikki** 0.1.26 | ikki | **14 MiB** |
| [Ryot](https://github.com/IgnisDa/ryot) 10.6.0 | Ryot 198 ＋ PostgreSQL 55 | 253 MiB |
| [Yamtrack](https://github.com/FuzzyGrim/Yamtrack) 0.26.3 | Yamtrack 353 ＋ Redis 7 | 359 MiB |

2026-12-23 に GitHub Actions で測りました。それぞれの公式の構成で新しく入れた空の状態で、
最初の画面を開いて2分後の `docker stats` の値です（3回の中央値）。どれも、使うと増えます。
測ったスクリプトは [bench/memory](bench/memory) にあります。

## できること

**記録**
- アニメ、漫画、ゲーム、映画、ドラマ、本、オーディオブック、ポッドキャスト、音楽、コミック、ビジュアルノベル
- 話・章・巻・シーズンごとの進み具合。見返し・読み返しも1回ずつ、日付つきで残る
- ホームの「+1」で次の話・章・巻へ。評価と状態は、作品のページかカードの右クリックから1回押すだけ
- リスト（ウォッチリスト・進行中・完了・所持・リマインダー・自分で作ったもの）。共同編集もできる
- 放送予定のカレンダー、統計、ジャンル・人物・シリーズのページ

**みんなで**
- サーバーの全員が読めるレビュー。返信といいねができ、自分だけのレビューにもできる
- 評価は5段階・10段階・100点・顔3段階から、人ごとに選べる
- 友だちの評価がどのカードにも出る。人ごとのページで、評価の高い順や、自分がまだ記録していないものだけを見られる
- みんなのレビューの一覧と、友だちと評価を比べるページ
- アカウントのない人にも見せられる、読むだけの共有リンク

**作品の情報の取得元**：AniList、MyAnimeList、MangaUpdates、IGDB、Giant Bomb、TMDB、TVDB、
Open Library、Google Books、Hardcover、Audible、iTunes、Listen Notes、Spotify、
MusicBrainz、YouTube Music、Metron、VNDB。手で作品を足すこともできます。
検索欄（`/` キー）は1つで、自分の一覧とすべての種類をまとめて探します。
キーが要る取得元は、**設定 → 取得元** の画面か環境変数でキーを設定すると使えるようになります。

**ほかのサービスとのつながり**
- 取り込み：Ryot、AniList、MyAnimeList、Trakt、IMDb、Goodreads、The StoryGraph、IGDB、Grouvee
- [Kavita](https://www.kavitareader.com/) の読書の進み具合と、[Navidrome](https://www.navidrome.org/) の再生を取り込む
- 試験的：Jellyfin・Emby・Plex・Kodi の Webhook を受ける。Radarr・Sonarr へ追加する
- 通知：Discord、ntfy、Gotify、Apprise、Pushbullet、Pushover、Pushsafer、Telegram、メール

**アカウント**：名前とパスワード、または OpenID Connect（Authentik、Keycloak など）。
パスワードでログインする場合は、パスキーと、認証アプリのコード（回復コードつき）も使えます。
[JSON API](docs/api.md) 用の API トークン。

**画面**：日本語と英語、ライトとダーク。アプリとして入れられる（PWA）。
ジャンルとタグの名前も日本語で出ます。管理者がオンにすると、[あらすじをサーバーの中で日本語に訳します](docs/translation.md)
（初めはオフ。オンにするまで何も取りにいきません）。

<p align="center">
  <img src="docs/images/person-ja.png" alt="友だちが評価した作品" width="49%">
  <img src="docs/images/compare.png" alt="友だちと評価を比べる" width="49%">
</p>

## すぐに試す

Docker Compose で動かします。

```yaml
services:
  ikki:
    image: ghcr.io/ruruthegeek/ikki:latest
    restart: unless-stopped
    ports: ["8000:8000"]
    volumes: ["data:/data"]
    environment:
      IKKI_BASE_URL: http://localhost:8000
      IKKI_DEFAULT_LANGUAGE: ja
      # IKKI_TMDB_ACCESS_TOKEN: ...   # 映画とドラマ
      # IKKI_IGDB_CLIENT_ID: ...      # ゲーム
      # IKKI_IGDB_CLIENT_SECRET: ...
volumes:
  data:
```

```sh
docker compose up -d
```

http://localhost:8000 を開いて登録します。**最初のアカウントが管理者になります。**
そのあと `IKKI_DISABLE_SIGNUP=true` にして、友だちは「設定 → ユーザー」から足すか、
ID プロバイダ（SSO）でログインしてもらいます。

イメージは root 以外のユーザーで動き、データはすべて `/data/ikki.db` に入ります。
自分で決めたフォルダに置くときは [Data directory](docs/configuration.md#data-directory)（英語）を見てください。
`linux/amd64` と `linux/arm64` のイメージがあります。

### Docker を使わずに

Go 1.27 以上が要ります。C のコンパイラは要りません。

```sh
git clone https://github.com/rurutheGeek/ikki
cd ikki
go build -o ikki ./cmd/ikki
./ikki serve
```

## 設定

サーバーの設定は環境変数で行います。どの変数も、末尾に `_FILE` を付けるとファイルから読みます
（Docker の secrets 用）。よく使うもの：

| 変数 | 意味 |
| --- | --- |
| `IKKI_BASE_URL` | ikki を開くときのアドレス。SSO・Webhook・共有リンクに使う |
| `IKKI_DEFAULT_LANGUAGE` | `ja` または `en`。ログイン前と新しいユーザーの言語 |
| `IKKI_DISABLE_SIGNUP` | 最初の1人だけが登録でき、残りは管理者が足す |
| `IKKI_OIDC_ISSUER`、`IKKI_OIDC_CLIENT_ID`、`IKKI_OIDC_CLIENT_SECRET` | OpenID Connect でログインする |
| `IKKI_TMDB_ACCESS_TOKEN` | 映画とドラマ |
| `IKKI_IGDB_CLIENT_ID`、`IKKI_IGDB_CLIENT_SECRET` | ゲーム |
| `IKKI_MAL_CLIENT_ID` | アニメと漫画の2つ目の取得元として MyAnimeList を使う |

全部の一覧と、各キーの取り方は [docs/configuration.md](docs/configuration.md)（英語）にあります。

## Ryot から移る

Ryot で全部を書き出します（取り込みと書き出しの設定のページ）。ikki で
「設定 → 取り込みと書き出し」を開き、「Ryot / ikki (JSON)」を選んでファイルを上げます。
記録・評価・レビュー・リストが移ります（フィットネスのデータは飛ばします）。
同じファイルを2回取り込んでも、二重にはなりません。

## バックアップと更新

動かしたままバックアップを取れます。

```sh
docker compose exec ikki /ikki backup /data/backup.db
docker compose cp ikki:/data/backup.db .
```

バックアップはふつうの SQLite のファイルです。戻し方は
[Restoring a backup](docs/configuration.md#restoring-a-backup)（英語）にあります。

更新は、新しいイメージを取ってきて起動し直すだけです。変わったことは [CHANGELOG.md](CHANGELOG.md)（英語）にあります。

```sh
docker compose pull
docker compose up -d
```

データベースの変更は、`/data/ikki-before-NNNN.db` に控えを取ってから、起動時に入ります。前の版に戻すときは
[Going back to an older version](docs/configuration.md#going-back-to-an-older-version)（英語）を見てください。

## 開発

```sh
go vet ./...
go test ./...          # 単体テストと結合テスト。ネットにはつながない
go test -race ./...    # C のコンパイラが要る
go test -tags live ./internal/providers/...   # 本物のサービスにつなぐ
```

`cmd/ikki` の結合テストは、本物の画面の処理と SQLite を、偽の取得元と偽の OpenID プロバイダで動かします。
テストの考え方は [docs/test-design.ja.md](docs/test-design.ja.md)、設計は [docs/design.ja.md](docs/design.ja.md) にあります。

```
cmd/ikki              入口、部品のつなぎ、結合テスト
internal/web          画面の処理、テンプレート、静的ファイル
internal/store        データベース
internal/providers    作品の情報の取得元（AniList、TMDB、IGDB など）
internal/importers    ほかのサービスからの取り込み
internal/integrations Kavita、Navidrome、Jellyfin、Plex、Radarr など
internal/notify       通知
internal/transfer     Ryot と同じ形式の取り込みと書き出し
```

Issue とプルリクエストを歓迎します。大きな変更は、先に Issue で相談してください。

## セキュリティ

脆弱性は公開の Issue ではなく、
[GitHub のセキュリティアドバイザリ](https://github.com/rurutheGeek/ikki/security/advisories/new)
から非公開で知らせてください。

## ライセンス

Ryot と同じ [GPL-3.0](LICENSE) です。

- デザインと機能は、IgnisDa さんの [Ryot](https://github.com/IgnisDa/ryot) にならっています。
- 画面の中の記号は [Tabler Icons](https://tabler.io/icons)（MIT）です。
- TMDB のロゴ（`internal/web/static/tmdb.svg`）は TMDB の商標で、GPL の対象ではありません。TMDB の
  [利用規約](https://www.themoviedb.org/api-terms-of-use)に従って出典として表示します。This product uses TMDB and
  the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB.
- 翻訳には、株式会社プログメイトの [ZeroPoint-MT-en-ja-0.06B](https://huggingface.co/ZeroPoint-AI/ZeroPoint-MT-en-ja-0.06B-v0.1)（Apache-2.0）を使います。
  モデルは ikki に含まれず、管理者が翻訳をオンにしたときだけ取りにいきます。
- 作品の情報と画像は、上に挙げた取得元のもので、権利はそれぞれの持ち主にあります。
  キーを使うときは、各サービスの利用規約に従ってください。
