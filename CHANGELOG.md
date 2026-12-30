# Changelog

One entry for each version. Everything in between is in the
[commits](https://github.com/rurutheGeek/ikki/commits/main).

## 0.3.0 — 2026-12-30

- Plugins can add kinds of works, with fields, words and genres of their own. A description in
  `plugin.json` is enough; ratings, reviews, collections, statistics and exports come with ikki.
- [Restaurants](https://github.com/rurutheGeek/ikki-plugin-restaurants) is the first one: places
  found in OpenStreetMap, and what you ordered and its price on every visit.
- Works entered by hand can be changed in the browser.
- `GET /api/v1/lots` lists the kinds of works and their fields.

## 0.2.0 — 2026-12-28

- Plugins, in the browser and on the server, with a list to browse and add them from. Steam, GOG,
  Epic Games, fitness and recommendations are plugins to add; the calendar, statistics,
  integrations and other parts can be turned off.
- Following authors, studios and game companies, with a page of what is to come and a
  notification about each new work.
- A page for each person: the average, how many of each star, and their works, reviews and
  follows, with filters.
- Volumes, chapters, episodes and whether a work has ended, on its card and page.
- Notifications inside ikki, next to the ones it sends out.
- A menu on every card to rate and record in place, with undo, and one search for every kind.
- Everyone's ratings on every card, and private memos on works.
- Passkeys and authenticator apps for password logins, and a way back in without the password.
- Descriptions translated into Japanese on the server, for those who turn it on, and official
  Japanese titles.
- API keys of the sources entered in the interface.
- Moving from Ryot straight from its database, workouts and measurements included.
- Less memory: about 10 MiB when idle.
- A copy of the database before an update changes it. An older version does not start on a
  database that a newer one changed.

## 0.1.0 — 2026-12-18

The first version: a Go and SQLite take on Ryot, without its fitness tracking.

- Records, ratings, reviews and collections for eleven kinds of media, from eighteen sources or by hand.
- Everyone's ratings and reviews on a work, comparing ratings, and share links.
- Imports, integrations, notifications, a calendar, statistics and a JSON API.
- Passwords or OpenID Connect.
- English and Japanese.
