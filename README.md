<p align="center">
  <img src="internal/web/static/icon.svg" width="88" alt="">
</p>

<h1 align="center">ikki</h1>

<p align="center">
  <b>A self-hosted review site</b><br>
  Rate and review anime, manga, games, movies, books and music, all in one place.<br>
  Lightweight, written in Go, and designed for servers with little memory.
</p>

<p align="center">
  <a href="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml"><img src="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/rurutheGeek/ikki" alt="License: GPL-3.0"></a>
  <a href="https://github.com/rurutheGeek/ikki/pkgs/container/ikki"><img src="https://img.shields.io/badge/image-ghcr.io-blue?logo=docker&logoColor=white" alt="Container image"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/rurutheGeek/ikki" alt="Go version">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#compared-with-ryot">Compared with Ryot</a> ·
  <a href="docs/configuration.md">Configuration</a> ·
  <a href="docs/integrations.md">Integrations</a> ·
  <a href="docs/plugins.md">Plugins</a> ·
  <a href="docs/api.md">API</a> ·
  <a href="README.ja.md">日本語</a>
</p>

<p align="center">
  <img src="docs/images/item.png" alt="A work with your record and another person's rating" width="860">
</p>

## About

ikki is a review site written in Go and based on [Ryot](https://github.com/IgnisDa/ryot). It puts ratings and reviews first, and aims to be quick to use and light to run. It covers eleven kinds of works: anime, manga, video games, movies, shows, books, audiobooks, podcasts, music, comics and visual novels. Their details come from eighteen databases, AniList, IGDB and TMDB among them.

SQLite is the only database; PostgreSQL and Redis are not needed. ikki ships as a 14 MB (compressed) container image, or as a binary with a second one for the server side of plugins. The interface is in English and Japanese.

<p align="center">
  <img src="docs/images/person.png" alt="The page of one person" width="49%">
  <img src="docs/images/compare.png" alt="Comparing ratings" width="49%">
</p>

## Compared with Ryot

| Feature | ikki | Ryot |
| :--- | :---: | :---: |
| Ratings and reviews (public or private, with replies) | ✅ | ✅ |
| History, collections, calendar, statistics | ✅ | ✅ |
| Recommendations | Plugin | ✅ |
| Everyone's ratings on the card of a work | ✅ | ❌ |
| Feed of everyone's new reviews | ✅ | ❌ |
| Ratings and reviews by person, comparing ratings | ✅ | ❌ |
| Quick menu (right-click or long-press to rate or set the state, with undo) | ✅ | ❌ |
| One search for every kind of work | ✅ | ❌ |
| Machine translation of descriptions (English to Japanese, on your server) | ✅ | ❌ |
| Plugins that add features | ✅ | ❌ |
| Kinds of your own, such as restaurants | Plugin | ❌ |
| Interface in several languages (one JSON file adds a language) | ✅ | ❌ |
| Logging in with a passkey | ✅ | ❌ |
| Private memo on each work | ✅ | ❌ |
| Entering time played or watched | ✅ | ✅ |
| Following authors and studios, notifications about new works | ✅ | ✅ |
| Share links, shared collections | ✅ | ✅ |
| Workouts and body measurements | Plugin | ✅ |
| Entering the API keys of sources in the interface | ✅ | ❌ |
| Two-factor authentication, OpenID Connect | ✅ | ✅ |
| Kavita and Navidrome | Experimental | ❌ |
| Komga and Audiobookshelf | ❌ | ✅ |
| Jellyfin, Emby, Plex, Kodi, Radarr and Sonarr | Experimental | ✅ |
| Recording from streaming sites (browser extension) | ❌ | ✅ |
| Database | SQLite (built in) | PostgreSQL |
| Memory when idle | 10 MiB | 256 MiB |

Compared with the source code of Ryot on 2026-12-25. See [docs/integrations.md](docs/integrations.md) for the integrations, [docs/plugins.md](docs/plugins.md) for plugins and [docs/api.md](docs/api.md) for the API.

### Memory

| Service | Containers | Memory when idle |
| --- | --- | ---: |
| **ikki** 0.2.0 | ikki | **10 MiB** |
| [Ryot](https://github.com/IgnisDa/ryot) 10.6.0 | Ryot 200 + PostgreSQL 56 | 256 MiB |
| [Yamtrack](https://github.com/FuzzyGrim/Yamtrack) 0.26.3 | Yamtrack 353 + Redis 6 | 359 MiB |

Measured on 2026-12-28 on GitHub Actions: each service in the setup its own project
documents, newly installed and empty, two minutes after opening the first page. The
figure is that of `docker stats`, the median of three runs. Memory grows with use in all
of them. The script is in [bench/memory](bench/memory).

## Quick start

With Docker Compose:

```yaml
services:
  ikki:
    image: ghcr.io/ruruthegeek/ikki:latest
    restart: unless-stopped
    ports: ["8000:8000"]
    volumes: ["data:/data"]
    environment:
      IKKI_BASE_URL: http://localhost:8000
      # IKKI_TMDB_ACCESS_TOKEN: ...   # movies and shows
      # IKKI_IGDB_CLIENT_ID: ...      # video games
      # IKKI_IGDB_CLIENT_SECRET: ...
volumes:
  data:
```

```sh
docker compose up -d
```

Open http://localhost:8000 and sign up. **The first account becomes the admin.**
Then set `IKKI_DISABLE_SIGNUP=true` and add people under **Settings → Users**,
or let them sign in through your identity provider.

The image runs as a non-root user and stores everything in `/data/ikki.db`.
To keep the data in a folder of your own, see
[Data directory](docs/configuration.md#data-directory).
Images are built for `linux/amd64` and `linux/arm64`.

### Without Docker

Go 1.27 or later; no C compiler is needed.

```sh
git clone https://github.com/rurutheGeek/ikki
cd ikki
go build -o . ./cmd/...
./ikki serve
```

## Configuration

The server is set up through environment variables; each one also accepts a `_FILE`
suffix for Docker secrets. The ones you are most likely to need:

| Variable | Meaning |
| --- | --- |
| `IKKI_BASE_URL` | The address people open ikki at. Used for SSO, webhooks and share links |
| `IKKI_DISABLE_SIGNUP` | Only the first account can sign up; the admin adds the rest |
| `IKKI_OIDC_ISSUER`, `IKKI_OIDC_CLIENT_ID`, `IKKI_OIDC_CLIENT_SECRET` | Log in with OpenID Connect |
| `IKKI_TMDB_ACCESS_TOKEN` | Movies and shows |
| `IKKI_IGDB_CLIENT_ID`, `IKKI_IGDB_CLIENT_SECRET` | Video games |
| `IKKI_MAL_CLIENT_ID` | MyAnimeList as a second anime and manga source |

The full list, and how to get each key, is in [docs/configuration.md](docs/configuration.md).

## Moving from Ryot

Run this on the server of Ryot, with your Ryot user name:

```sh
curl -fsSLO https://raw.githubusercontent.com/rurutheGeek/ikki/main/scripts/ryot-export.sql
docker exec -i ryot-db psql -U postgres -v user=NAME < ryot-export.sql > ryot.json
```

For workouts and measurements, first add the plugin **Fitness** under **Settings → Plugins → Browse**.

In ikki, open **Settings → Import and export**, choose **Ryot / ikki (JSON)** and upload `ryot.json`.
History, ratings, reviews, collections, the works you entered by hand, workouts and measurements come
over. It only reads the database, one user at a time, and is tested with Ryot 10.6.0. A file from
Ryot's own export works too. Importing the same file twice does not create duplicates.

## Backups and upgrades

Back up while the server runs:

```sh
docker compose exec ikki /ikki backup /data/backup.db
docker compose cp ikki:/data/backup.db .
```

The backup is a normal SQLite file. To restore it, see
[Restoring a backup](docs/configuration.md#restoring-a-backup).

To upgrade, pull the new image and restart; [CHANGELOG.md](CHANGELOG.md) lists the larger changes.

```sh
docker compose pull
docker compose up -d
```

Database changes are applied on start, after the database was copied to
`/data/ikki-before-NNNN.db`. To go back, see
[Going back to an older version](docs/configuration.md#going-back-to-an-older-version).

## Development

```sh
go vet ./...
go test ./...          # unit and integration tests, no network needed
go test -race ./...    # needs a C compiler
go test -tags live ./internal/providers/... ./plugins   # talks to the real services
```

The integration tests in `cmd/ikki` drive the real handlers and SQLite with fake media
sources and a fake OpenID provider. Where things live:

```
cmd/ikki              entry point, wiring, integration tests
internal/web          handlers, templates and static files
internal/store        database access
internal/providers    media sources (AniList, TMDB, IGDB, …)
internal/importers    imports from other services
internal/integrations Kavita, Navidrome, Jellyfin, Plex, Radarr, …
internal/notify       notification platforms
internal/transfer     Ryot-compatible import and export
internal/plugins      loads plugins and runs their server.js
cmd/ikki-plugin       the process a server.js runs in
```

### Adding a language

Copy `internal/i18n/locales/en.json` to a file named after the language's code, such as
`fr.json`, write what the language calls itself in `language.name`, and translate the rest.
The file is all it takes: the language is then on the login page and in the settings. Texts
you leave out are shown in English. Genre names are optional, in
`internal/i18n/genres/<code>.tsv`. `go test ./internal/i18n` finds mistakes.

Issues and pull requests are welcome. For a larger change, please open an issue first.

## Security

Please report vulnerabilities privately through
[GitHub's security advisories](https://github.com/rurutheGeek/ikki/security/advisories/new),
not in a public issue.

## License

[GPL-3.0](LICENSE). Design and features are based on [Ryot](https://github.com/IgnisDa/ryot) by IgnisDa (GPL-3.0).

Icons are [Tabler Icons](https://tabler.io/icons) (MIT). The exercises come from the [Free Exercise DB](https://github.com/yuhonas/free-exercise-db) (public domain); their pictures and instructions load from GitHub. Translation uses [ZeroPoint-MT-en-ja-0.06B](https://huggingface.co/ZeroPoint-AI/ZeroPoint-MT-en-ja-0.06B-v0.1) by Progmate Inc. (Apache-2.0). The model is not part of ikki; it is downloaded only when an admin turns translation on.

The TMDB logo (`internal/web/static/tmdb.svg`) is a trademark of TMDB, not covered by the GPL. It is shown to credit TMDB, as its [terms](https://www.themoviedb.org/api-terms-of-use) ask. This product uses TMDB and the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB.

Data and images belong to their sources and owners. Follow each source's terms when you use its key.
