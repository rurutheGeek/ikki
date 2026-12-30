<p align="center">
  <img src="internal/web/static/icon.svg" width="88" alt="">
</p>

<h1 align="center">ikki</h1>

<p align="center">
  <b>セルフホスト可能なレビューサイト</b><br>
  アニメ・漫画・ゲーム・映画・本・音楽の感想を、まとめて記録しよう。<br>
  メモリの限られたサーバー向けに設計された、Go製の軽量アプリ。
</p>

<p align="center">
  <a href="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml"><img src="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/rurutheGeek/ikki" alt="ライセンス：GPL-3.0"></a>
  <a href="https://github.com/rurutheGeek/ikki/pkgs/container/ikki"><img src="https://img.shields.io/badge/image-ghcr.io-blue?logo=docker&logoColor=white" alt="コンテナイメージ"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/rurutheGeek/ikki" alt="Go のバージョン">
</p>

<p align="center">
  <a href="#インストール">インストール</a> ·
  <a href="#ryot-との比較">Ryot との比較</a> ·
  <a href="docs/configuration.md">設定</a> ·
  <a href="docs/integrations.md">連携</a> ·
  <a href="docs/plugins.md">プラグイン</a> ·
  <a href="docs/api.md">API</a> ·
  <a href="README.md">English</a>
</p>

<p align="center">
  <img src="docs/images/item-dark-ja.png" alt="作品のページ（ダーク）" width="860">
</p>

## 概要

ikki は、[Ryot](https://github.com/IgnisDa/ryot) をもとに Go で開発したレビューサイト。評価とレビューを中心に据え、記録の手軽さと軽量さを重視している。アニメ、漫画、ゲーム、映画、ドラマ、本、オーディオブック、ポッドキャスト、音楽、コミック、ビジュアルノベルの11種類に対応し、作品情報は AniList や IGDB、TMDB など18のデータベースから取得する。

データベースは SQLite のみで、PostgreSQL や Redis は不要。14 MB（圧縮時）のコンテナイメージ、または実行ファイル（本体と、プラグインのサーバー側を動かす補助の2つ）として配布している。画面は日本語と英語に対応。

<p align="center">
  <img src="docs/images/person-ja.png" alt="ユーザーページ" width="49%">
  <img src="docs/images/compare.png" alt="評価の比較" width="49%">
</p>

## Ryot との比較

| 機能 | ikki | Ryot |
| :--- | :---: | :---: |
| 評価とレビュー（公開・非公開、返信） | ✅ | ✅ |
| 履歴、リスト、カレンダー、統計 | ✅ | ✅ |
| おすすめ作品の表示 | プラグイン | ✅ |
| 作品カードに全ユーザーの評価を表示 | ✅ | ❌ |
| 全ユーザーの新着レビュー一覧 | ✅ | ❌ |
| ユーザー別の評価・レビュー一覧、評価の比較 | ✅ | ❌ |
| クイックメニュー（右クリック・長押しで評価や状態を記録、取り消しも可） | ✅ | ❌ |
| 全種類の作品の横断検索 | ✅ | ❌ |
| あらすじの機械翻訳（英語から日本語、サーバー内で処理） | ✅ | ❌ |
| プラグインによる機能の追加 | ✅ | ❌ |
| 飲食店など、作品の種類の追加 | プラグイン | ❌ |
| 画面の多言語対応（JSON ファイル1つで言語を追加） | ✅ | ❌ |
| パスキーによるログイン | ✅ | ❌ |
| 作品ごとのメモ | ✅ | ❌ |
| プレイ時間・視聴時間の入力 | ✅ | ✅ |
| 作者・制作会社のフォローと新作の通知 | ✅ | ✅ |
| 共有リンク、リストの共同編集 | ✅ | ✅ |
| 筋トレ・体重の記録 | プラグイン | ✅ |
| 作品情報の API キーを画面から登録 | ✅ | ❌ |
| 二段階認証、OpenID Connect | ✅ | ✅ |
| Kavita、Navidrome との連携 | 試験的 | ❌ |
| Komga、Audiobookshelf との連携 | ❌ | ✅ |
| Jellyfin、Emby、Plex、Kodi、Radarr、Sonarr との連携 | 試験的 | ✅ |
| 動画配信サイトの視聴を自動記録（ブラウザ拡張） | ❌ | ✅ |
| 必要なデータベース | SQLite（内蔵） | PostgreSQL |
| 待機時のメモリ使用量 | 10 MiB | 256 MiB |

2026-12-25 時点の Ryot のソースコードと比較。連携の詳細は [docs/integrations.md](docs/integrations.md)、プラグインは [docs/plugins.md](docs/plugins.md)、API は [docs/api.md](docs/api.md)（いずれも英語）を参照。

### メモリ使用量

| サービス | 構成 | 待機時のメモリ使用量 |
| --- | --- | ---: |
| **ikki** 0.2.0 | ikki | **10 MiB** |
| [Ryot](https://github.com/IgnisDa/ryot) 10.6.0 | Ryot 200 ＋ PostgreSQL 56 | 256 MiB |
| [Yamtrack](https://github.com/FuzzyGrim/Yamtrack) 0.26.3 | Yamtrack 353 ＋ Redis 6 | 359 MiB |

測定条件：2026-12-28、GitHub Actions 上で各プロジェクトの公式構成を新規インストール。初回アクセスから2分後の `docker stats` の値、3回の中央値。使用状況に応じて増加。測定スクリプトは [bench/memory](bench/memory) を参照。

## インストール

Docker Compose の設定例：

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

http://localhost:8000 にアクセスし、アカウントを作成。**最初のアカウントが管理者になる。** 以降は `IKKI_DISABLE_SIGNUP=true` で新規登録を停止し、「設定 → ユーザー」から追加するか、OpenID Connect でログインする。

データの保存先は `/data/ikki.db`。任意のフォルダに保存する場合は、[Data directory](docs/configuration.md#data-directory)（英語）を参照。コンテナは非 root ユーザーで動作し、`linux/amd64` と `linux/arm64` に対応する。

### ソースからビルド

Go 1.27 以上が必要。C コンパイラは不要。

```sh
git clone https://github.com/rurutheGeek/ikki
cd ikki
go build -o . ./cmd/...
./ikki serve
```

## 設定

サーバーの設定は環境変数で指定する。変数名の末尾に `_FILE` を付けると、ファイルから値を読み込む（Docker secrets 用）。主な変数：

| 変数 | 内容 |
| --- | --- |
| `IKKI_BASE_URL` | 公開 URL。OpenID Connect、Webhook、共有リンクで使用 |
| `IKKI_DEFAULT_LANGUAGE` | 既定の言語。`ja` または `en` |
| `IKKI_DISABLE_SIGNUP` | 新規登録の停止。最初のアカウントのみ作成可能 |
| `IKKI_OIDC_ISSUER`、`IKKI_OIDC_CLIENT_ID`、`IKKI_OIDC_CLIENT_SECRET` | OpenID Connect |
| `IKKI_TMDB_ACCESS_TOKEN` | 映画・ドラマの作品情報 |
| `IKKI_IGDB_CLIENT_ID`、`IKKI_IGDB_CLIENT_SECRET` | ゲームの作品情報 |
| `IKKI_MAL_CLIENT_ID` | アニメ・漫画の作品情報（MyAnimeList） |

作品情報の API キーは「設定 → 取得元」でも登録可能。全項目と API キーの取得方法は [docs/configuration.md](docs/configuration.md)（英語）を参照。

## Ryot からの移行

Ryot のサーバーで、Ryot のユーザー名を指定して実行する。

```sh
curl -fsSLO https://raw.githubusercontent.com/rurutheGeek/ikki/main/scripts/ryot-export.sql
docker exec -i ryot-db psql -U postgres -v user=ユーザー名 < ryot-export.sql > ryot.json
```

筋トレや体重の記録も移す場合は、先に「設定 → プラグイン → 探す」で「フィットネス」を追加する。

ikki の「設定 → 取り込みと書き出し」で「Ryot / ikki（JSON）」を選択し、`ryot.json` をアップロードする。履歴・評価・レビュー・リスト・手動で登録した作品に加え、筋トレと体重などの測定も引き継ぐ。データベースは読み取りのみで、1 ユーザーずつ実行する。Ryot 10.6.0 で動作確認済み。Ryot のエクスポート機能で作成したファイルにも対応。同じファイルを再度読み込んでも重複しない。Ryot 形式でのエクスポートにも対応。

## バックアップとアップデート

バックアップはサーバーの稼働中に実行可能。

```sh
docker compose exec ikki /ikki backup /data/backup.db
docker compose cp ikki:/data/backup.db .
```

出力は通常の SQLite ファイル。復元手順は [Restoring a backup](docs/configuration.md#restoring-a-backup)（英語）を参照。

アップデートは、最新イメージの取得と再起動のみ。主な変更点は [CHANGELOG.md](CHANGELOG.md)（英語）を参照。

```sh
docker compose pull
docker compose up -d
```

データベースの更新は起動時に自動で実行し、直前の状態を `/data/ikki-before-NNNN.db` に保存する。以前のバージョンに戻す手順は [Going back to an older version](docs/configuration.md#going-back-to-an-older-version)（英語）を参照。

## 開発

```sh
go vet ./...
go test ./...          # 単体テストと結合テスト（通信なし）
go test -race ./...    # C コンパイラが必要
go test -tags live ./internal/providers/... ./plugins   # 実際の外部サービスに接続
```

`cmd/ikki` の結合テストは、実際のハンドラと SQLite に、模擬の取得元と OpenID プロバイダを組み合わせて実行する。テスト方針は [docs/test-design.ja.md](docs/test-design.ja.md)、設計は [docs/design.ja.md](docs/design.ja.md) を参照。

```
cmd/ikki              エントリーポイント、結合テスト
internal/web          ハンドラ、テンプレート、静的ファイル
internal/store        データベースアクセス
internal/providers    作品情報の取得（AniList、TMDB、IGDB など）
internal/importers    他サービスからのインポート
internal/integrations 外部連携（Kavita、Navidrome、Jellyfin など）
internal/notify       通知
internal/transfer     Ryot 互換のインポート・エクスポート
internal/plugins      プラグインの読み込みと server.js の実行
cmd/ikki-plugin       server.js を動かす別プロセス
```

### 言語の追加

`internal/i18n/locales/en.json` を言語コードの名前（`fr.json` など）で複製し、`language.name` にその言語での名称を、残りに訳文を記入する。ファイルを置くだけで、ログイン画面と設定の言語欄に表示される。未訳の文は削除してよく、英語で表示される。ジャンル名は任意で `internal/i18n/genres/<コード>.tsv` に記入する。`go test ./internal/i18n` で記入漏れや誤りを検査できる。

Issue・プルリクエスト歓迎。大きな変更は、事前に Issue で相談を。

## セキュリティ

脆弱性の報告は、公開の Issue ではなく [GitHub のセキュリティアドバイザリ](https://github.com/rurutheGeek/ikki/security/advisories/new)（非公開）へ。

## ライセンス

[GPL-3.0](LICENSE)。デザインと機能は、IgnisDa 氏の [Ryot](https://github.com/IgnisDa/ryot)（GPL-3.0）に基づく。

アイコンには [Tabler Icons](https://tabler.io/icons)（MIT）、翻訳には株式会社プログメイトの [ZeroPoint-MT-en-ja-0.06B](https://huggingface.co/ZeroPoint-AI/ZeroPoint-MT-en-ja-0.06B-v0.1)（Apache-2.0）を使用。翻訳モデルは ikki に含まれず、管理者が翻訳を有効にした場合のみダウンロードする。

TMDB のロゴ（`internal/web/static/tmdb.svg`）は TMDB の商標であり、GPL の対象外。[利用規約](https://www.themoviedb.org/api-terms-of-use)に基づき、出典として表示している。This product uses TMDB and the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB.

作品情報と画像の権利は、各取得元および権利者に帰属する。API キーは各サービスの規約に従って利用すること。
