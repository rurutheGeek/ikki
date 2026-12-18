# ikki

A lightweight, self-hosted tracker for anime, manga, games, movies, shows, books and more —
for a small group of friends who want to see each other's ratings and reviews.

ikki is a Go rewrite of [Ryot](https://github.com/IgniteTechnologies/ryot) that keeps its
design and features (without fitness tracking) but runs as one small binary with SQLite.
It idles at a few tens of MB of memory, and features you do not use (imports, notifications,
integrations) start no background work at all.

[日本語](README.ja.md)

## Features

- Anime, manga, video games, movies, shows, books, audiobooks, podcasts, music, comics and visual novels
- Search AniList, MyAnimeList, MangaUpdates, IGDB, Giant Bomb, TMDB, TVDB, Open Library,
  Google Books, Hardcover, Audible, iTunes, Listen Notes, VNDB and more; or add works by hand
- Progress per episode, chapter, volume or season; history with start and finish dates
- Ratings out of 5, 10, 100 or a 3-point smiley — each user picks their own scale
- Public reviews everyone on the server can read, with replies and likes; private reviews
- Activity feed and a page that compares your ratings with a friend's
- Collections (watchlist, in progress, completed, owned, reminders, your own), shareable with collaborators
- Calendar of upcoming episodes, statistics, genres, people and series pages
- Import from Ryot's JSON export and other services; export everything in Ryot's format
- Notifications (Discord, ntfy, Gotify, Telegram, email, …) for new episodes, reviews and reminders
- Integrations: reading progress from Kavita, plays from Navidrome, webhooks from Jellyfin/Emby/Plex/Kodi, pushing to Radarr/Sonarr
- OpenID Connect login, API tokens with a JSON API, read-only share links
- English and Japanese interface, light and dark themes, installable as a PWA

## Run with Docker

```yaml
services:
  ikki:
    image: ghcr.io/ruruthegeek/ikki:main
    ports: ["8000:8000"]
    volumes: ["./data:/data"]
    environment:
      IKKI_BASE_URL: http://localhost:8000
      # IKKI_TMDB_ACCESS_TOKEN: ...   # enables movies and shows
```

Open http://localhost:8000 and sign up. The first account becomes the admin.
Set `IKKI_DISABLE_SIGNUP=true` afterwards and add your friends from **Settings → Users**.

## Build from source

Go 1.27 or later, no cgo:

```sh
go build -o ikki ./cmd/ikki
./ikki serve
```

## Documentation

- [Configuration](docs/configuration.md) — environment variables and media sources
- [Integrations](docs/integrations.md) — Kavita, Navidrome, Jellyfin, Plex, Radarr, Sonarr, …
- [JSON API](docs/api.md)

Back up with `ikki backup /path/to/file.db` (safe while the server runs), or copy the data directory while it is stopped.

## License

GPL-3.0, the same as Ryot. Icons are from [Tabler Icons](https://tabler.io/icons) (MIT).
