<p align="center">
  <img src="internal/web/static/icon.svg" width="88" alt="">
</p>

<h1 align="center">ikki</h1>

<p align="center">
  A lightweight, self-hosted tracker for anime, manga, games, movies, books and more —<br>
  for a small group of friends who want to read each other's ratings and reviews.
</p>

<p align="center">
  <a href="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml"><img src="https://github.com/rurutheGeek/ikki/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/rurutheGeek/ikki" alt="License: GPL-3.0"></a>
  <a href="https://github.com/rurutheGeek/ikki/pkgs/container/ikki"><img src="https://img.shields.io/badge/image-ghcr.io-blue?logo=docker&logoColor=white" alt="Container image"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/rurutheGeek/ikki" alt="Go version">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="docs/configuration.md">Configuration</a> ·
  <a href="docs/integrations.md">Integrations</a> ·
  <a href="docs/api.md">API</a> ·
  <a href="README.ja.md">日本語</a>
</p>

<p align="center">
  <img src="docs/images/item.png" alt="A work with your records and a friend's rating" width="860">
</p>

## Why ikki

ikki is a Go rewrite of [Ryot](https://github.com/IgnisDa/ryot). It keeps Ryot's design and
features (except fitness tracking) and its export format, but is built for a home server
with a few users:

|  | ikki |
| --- | --- |
| Runs as | One static binary, or an 8 MB (compressed) container image |
| Database | SQLite in one file — no PostgreSQL |
| Memory | About 14 MiB idle ([compared with others](#memory)) |
| Unused features | Imports, notifications and integrations start no background work until you set them up |
| Moving from Ryot | Import Ryot's JSON export as is; export back in the same format |

### Memory

| Service | Containers | Memory when idle |
| --- | --- | ---: |
| **ikki** 0.1.26 | ikki | **14 MiB** |
| [Ryot](https://github.com/IgnisDa/ryot) 10.6.0 | Ryot 198 + PostgreSQL 55 | 253 MiB |
| [Yamtrack](https://github.com/FuzzyGrim/Yamtrack) 0.26.3 | Yamtrack 353 + Redis 7 | 359 MiB |

Measured on 2026-12-23 on GitHub Actions: each service in the setup its own project
documents, newly installed and empty, two minutes after opening the first page. The
figure is that of `docker stats`, the median of three runs. Memory grows with use in all
of them. The script is in [bench/memory](bench/memory).

## Features

**Tracking**
- Anime, manga, video games, movies, shows, books, audiobooks, podcasts, music, comics and visual novels
- Progress by episode, chapter, volume or season; every watch-through or re-read is its own entry with dates
- “+1” on the home page for the next episode, chapter or volume; rating and state in one press on a work's page or a right-click on any card
- Collections (watchlist, in progress, completed, owned, reminders and your own), shared with collaborators
- Calendar of upcoming episodes, statistics, and pages for genres, people and series

**Together**
- Reviews everyone on the server can read, with replies and likes — or keep one private
- Ratings out of 5, 10, 100 or a 3-point smiley; each person picks their own scale
- Friends' ratings on every card, and a page for each person: what they reviewed, best first, or only what you have no record of
- An activity feed and a page that compares your ratings with a friend's
- Read-only share links for people without an account

**Sources** — search AniList, MyAnimeList, MangaUpdates, IGDB, Giant Bomb, TMDB, TVDB,
Open Library, Google Books, Hardcover, Audible, iTunes, Listen Notes, Spotify,
MusicBrainz, YouTube Music, Metron and VNDB, or add a work by hand.
One search box (`/`) looks through your own works and every kind at once.
Sources that need a key are turned on by setting it, either under
**Settings → Sources** or with an environment variable.

**Accounts**
- Several people on one server, with name and password or OpenID Connect (Authentik, Keycloak, …)
- Passkeys, and authenticator-app codes with recovery codes, for password logins
- API tokens for the [JSON API](docs/api.md)

**Connections**
- Import from Ryot, AniList, MyAnimeList, Trakt, IMDb, Goodreads, The StoryGraph, IGDB and Grouvee
- Reading progress from [Kavita](https://www.kavitareader.com/) and plays from [Navidrome](https://www.navidrome.org/)
- Experimental: webhooks from Jellyfin, Emby, Plex and Kodi; adding to Radarr and Sonarr
- Notifications through Discord, ntfy, Gotify, Apprise, Pushbullet, Pushover, Pushsafer, Telegram and email

**Interface** — English and Japanese, light and dark, installable as an app (PWA).
Genre and tag names are shown in Japanese too, and an admin can turn on
[translation of descriptions into Japanese](docs/translation.md), done on the server
by a small model (off by default; nothing is downloaded until it is turned on).
The side menu is resized or closed by dragging its edge, opened and closed with
Ctrl+B (⌘B), and each person chooses what it lists.

<p align="center">
  <img src="docs/images/person.png" alt="What a friend reviewed, in the dark theme" width="49%">
  <img src="docs/images/compare.png" alt="Comparing ratings with a friend" width="49%">
</p>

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
Then set `IKKI_DISABLE_SIGNUP=true` and add your friends under **Settings → Users**,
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
go build -o ikki ./cmd/ikki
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

Make a full export in Ryot (its imports and exports settings). In ikki, open
**Settings → Import and export**, choose **Ryot / ikki (JSON)** and upload the file. History, ratings,
reviews and collections come over; fitness data is skipped. Importing the same file
twice does not create duplicates.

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
go test -tags live ./internal/providers/...   # talks to the real services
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
```

Issues and pull requests are welcome. For a larger change, please open an issue first.

## Security

Please report vulnerabilities privately through
[GitHub's security advisories](https://github.com/rurutheGeek/ikki/security/advisories/new),
not in a public issue.

## License

[GPL-3.0](LICENSE), the same as Ryot.

- Design and features follow [Ryot](https://github.com/IgnisDa/ryot) by IgnisDa.
- Icons are [Tabler Icons](https://tabler.io/icons) (MIT).
- The TMDB logo (`internal/web/static/tmdb.svg`) is a trademark of TMDB, not covered by the GPL. It is shown
  to credit TMDB, as its [terms](https://www.themoviedb.org/api-terms-of-use) ask. This product uses TMDB and
  the TMDB APIs but is not endorsed, certified, or otherwise approved by TMDB.
- Translation uses [ZeroPoint-MT-en-ja-0.06B](https://huggingface.co/ZeroPoint-AI/ZeroPoint-MT-en-ja-0.06B-v0.1)
  by Progmate Inc. (Apache-2.0). The model is not part of ikki; it is downloaded only when an admin turns translation on.
- Data and images come from the sources listed above and belong to their owners;
  follow each source's terms when you use their keys.
