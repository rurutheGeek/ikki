# JSON API

Base path: `/api/v1`. Create a token in **Settings → Sharing and API** and send it as
`Authorization: Bearer <token>`. A token acts as the person who made it and sees what
they see: other people's private reviews and collections stay hidden.

- Bodies and answers are JSON. Send `Content-Type: application/json`.
- Ratings are always 0–100, whatever scale the person shows in the interface.
- Dates are `YYYY-MM-DD`.
- Errors answer with a status code and `{"error": "..."}`. A thing you may not see
  answers `404`, the same as one that does not exist.
- Lists that can be long take `limit` and `offset`.

`lot` is one of `anime`, `manga`, `video_game`, `movie`, `show`, `book`, `audio_book`,
`podcast`, `music`, `comic_book`, `visual_novel`.

## You and the people on this server

| Method | Path | Description |
|---|---|---|
| GET | `/me` | You, the kinds and sources this server has |
| PATCH | `/me` | Change your `name` and `preferences` (`language`, `color_scheme`, `review_scale`, `default_visibility`, `show_spoilers`, `disable_nsfw`, `disabled_lots`, `hidden_menu` (`dashboard`, `activity`, `collections`, `following`, `genres`, `calendar`, `statistics`, `compare`), `notifications`). Only the fields sent change |
| GET | `/lots` | The kinds of works, those of plugins too: `id`, `name`, `enabled` for you, the `states` an entry can have, `sources`; of a plugin also `plugin`, `parts`, and the `fields` of a work and the `entry_fields` of an entry (`name`, `label`, `type`, `columns`) |
| GET | `/users` | Everyone on this server (`id`, `name`) |
| GET | `/users/{id}/summary` | How many works somebody reviewed (`works`), how many of them they rated (`rated`), the `average` (0 to 100), the works with 1 to 5 `stars`, the written `reviews`, and the works of each kind (`kinds`). Private reviews only count for you |
| GET | `/users/{id}/ratings[?lot=anime][&stars=5][&genre=][&q=][&unrecorded=true][&sort=rating][&limit=][&offset=]` | The works somebody reviewed (`item`, `rating`, `posted_on`), newest first, or by `sort`: `rating` (best first), `lowest` or `title`. `stars` is 1 to 5 or `none`, `genre` an ID, `q` a part of the title. Private reviews are only in your own. `unrecorded=true` leaves out the works you have history or a rating of |
| GET | `/users/{id}/following` | The `people` somebody follows, and the works of them that are to come (`coming`: `item`, and `release` as exact as it is known) |
| GET | `/notifications[?limit=][&offset=]` | `unread` and your newest notifications (`items`): `kind` (`new_review`, `review_reply`, `new_episode`, `status_changed`, `released`, `reminder`, `new_work`), `message`, `reply` (the text of a reply), `is_spoiler`, `path` (the page it leads to), `read`, `created_on` |
| POST | `/notifications/read` | Mark all of them as read |
| GET | `/dashboard` | Your works in progress, upcoming releases and totals per kind |
| GET | `/translation` | Whether descriptions are translated into Japanese: `enabled`, `state`, `translated`, `pending` |
| PATCH | `/translation` | Turn translation on or off: `{"enabled": true}` (admins). `409` when `IKKI_TRANSLATION` fixes it |

## Works

| Method | Path | Description |
|---|---|---|
| GET | `/search?lot=anime&q=frieren[&source=anilist][&page=1]` | Search a source |
| POST | `/items` | Store a search result: `{"lot","source","identifier","title"}`. Answers the work with its `id` |
| POST | `/items/custom` | Make a work by hand. See below |
| GET | `/items/{id}` | The work with genres, people, series, suggestions, your history, the reviews you can see, the collections it is in, the average rating and, while translation is on, `translations` (`{"ja": "..."}`) |
| PATCH | `/items/{id}` | Change a work made by hand (its maker or an admin). Only the fields sent change |
| DELETE | `/items/{id}` | Take the work out of your library: your history, reviews and collection entries of it. Other people's records stay. A work you made by hand is deleted when nobody else recorded anything about it |
| POST | `/items/{id}/refresh` | Fetch the work again from its source |
| GET | `/media[?lot=anime][&state=in_progress][&q=][&sort=last_updated\|title\|release_date\|rating\|times_seen\|last_seen\|time_spent][&order=asc][&limit=][&offset=]` | Your works (of one kind with `lot`), with the state, progress, rating, the public ratings of `others` (`user_id`, `user`, `rating` out of 100) and the `collections` each is in (not In Progress and Completed, which repeat the state) |

A work made by hand:

```json
{
  "lot": "manga",
  "title": "外道外伝",
  "original_title": "",
  "description": "",
  "publish_year": 2021,
  "publish_date": "2021-04-01",
  "images": ["https://example.org/cover.jpg"],
  "genres": ["Crime"],
  "creators": [{"name": "渡邊ダイスケ", "role": "Story"}, {"name": "楠本哲"}],
  "specifics": {"volumes": 3}
}
```

Only `lot` and `title` are required. A creator without a role is `Creator`. A kind that a
plugin adds has its own fields in `"specifics": {"fields": {"address": "..."}}`; `/lots` lists them.

## History

| Method | Path | Description |
|---|---|---|
| POST | `/items/{id}/seen` | Add an entry. See below |
| PATCH | `/seen/{id}` | Change one of your entries. Fields left out keep their value |
| DELETE | `/seen/{id}` | Delete one of your entries |

```json
{
  "state": "in_progress",
  "progress": 30,
  "started_on": "2026-01-01",
  "finished_on": "",
  "extra": {"season": 1, "episode": 3, "chapter": 12.5, "volume": 2, "podcast_episode": 0, "platform": "", "completion": ""},
  "manual_time_spent_minutes": 0,
  "provider_watched_on": "",
  "fill_dates": true
}
```

`state` is `in_progress`, `on_a_hold`, `dropped` or `completed` (the default for a new
entry). When `progress` is left out it follows the episode, chapter or volume. With
`fill_dates`, a new entry without dates gets today as its start (in progress) or
finish (completed). The fields that a plugin's kind has for an entry are in `extra`:
`"fields": {"orders": [{"item": "Ramen", "price": 980}]}`. Completing a work also tells the integrations that push progress.

## Reviews and replies

| Method | Path | Description |
|---|---|---|
| POST | `/reviews` | Create, or with `id` update, your review: `{"id"?, "entity_lot":"metadata", "entity_id", "rating":80, "text", "is_spoiler", "visibility":"public", "extra":{"season","episode","chapter","podcast_episode"}}`. A rating or a text is required; `visibility` defaults to your preference. `entity_lot` is `metadata`, `metadata_group`, `person` or `collection` |
| GET | `/reviews/{id}` | One review with its replies and likes. A review of a work also has `progress` when the reviewer has history of it: `{"state","progress","position":{"volume",...},"minutes","platforms"}`, here and wherever reviews are listed |
| DELETE | `/reviews/{id}` | Delete your review |
| POST | `/reviews/{id}/comments` | Reply: `{"text"}` |
| DELETE | `/comments/{id}` | Delete your reply |
| POST | `/comments/{id}/like` | Like a reply, or take the like back. Answers `{"liked", "likes"}` |
| GET | `/activity[?user=&limit=&offset=]` | Newest reviews you can see, of everyone or of one person |
| GET | `/compare?user={id}[&limit=]` | Works you and another person both rated publicly, largest difference first |

A new public review tells the people tracking the work; a reply tells the review's author.

## Collections

| Method | Path | Description |
|---|---|---|
| GET | `/collections` | Your collections and the ones you collaborate on |
| POST | `/collections` | Make one: `{"name", "description", "collaborators":[user ids], "fields":[{"name","type"}]}`. `type` is `string`, `number`, `date` or `boolean` |
| GET | `/collections/{id}[?limit=&offset=]` | What is in it |
| PATCH | `/collections/{id}` | Change your collection. Only the fields sent change |
| DELETE | `/collections/{id}` | Delete your collection (not the built-in ones) |
| POST | `/collections/{id}/items` | Add: `{"entity_lot":"metadata", "entity_id", "information":{}}`. Only the collection's fields are kept from `information` |
| DELETE | `/collections/{id}/items?entity_id={id}[&entity_lot=metadata]` | Take out |

Collaborators can see inside and add or take out; only the owner can change or delete
the collection.

## Browsing

| Method | Path | Description |
|---|---|---|
| GET | `/calendar[?from=&to=]` | Releases of works you track. Default: today and the next 30 days |
| GET | `/statistics[?from=&to=]` | Your totals per kind, by year, ratings and top genres |
| GET | `/genres[?q=&limit=&offset=]` | Genres |
| GET | `/genres/{id}[?limit=&offset=]` | Works in a genre |
| GET | `/groups/{id}` | A series, its works and reviews |
| GET | `/people/{id}` | A person or a company, their works and reviews, and whether you follow them (`followed`) |
| PUT | `/people/{id}/follow` | Follow them: ikki tells you about their new works. It is the same as adding them to the Monitoring collection |
| DELETE | `/people/{id}/follow` | Stop following them |
| GET | `/suggestions[?lot=anime][&limit=][&offset=]` | Works you have not recorded and may like, best first (`items`, and whether there are `more`). `because` is the work of yours that speaks for it the most (`item`), or somebody who rated it well (`user`, `user_id`, `rating`) |

## Plugins

What a plugin stores is yours alone. See [plugins.md](plugins.md). Plugins are installed in
the browser, not with a token.

| Method | Path | Description |
|---|---|---|
| GET | `/plugins` | The plugins of this server, whether you turned each on (`enabled`), and whether an administrator turned it on for the server (`server`) |
| PATCH | `/plugins/{id}` | Turn one on or off for yourself: `{"enabled": true}` |
| POST | `/plugins/{id}/call/{method}` | Run a method of its [server.js](plugins.md#serverjs) with the JSON of the body as its arguments. `403` until an administrator allowed the server part |
| GET | `/plugins/{id}/data?prefix=` | What it stores for you, by key. With `prefix`, only the keys that start with it |
| GET | `/plugins/{id}/data/{key}` | One value. `404` when there is none |
| PUT | `/plugins/{id}/data/{key}` | Store any JSON, up to 1 MB. A key has up to 200 letters, digits and `_ . : -` |
| DELETE | `/plugins/{id}/data/{key}` | Delete one |

## Moving data in and out

| Method | Path | Description |
|---|---|---|
| GET | `/imports` | The import sources with their fields, whether one is running, and past reports |
| POST | `/imports` | Start an import: a `multipart/form-data` form with `source`, the source's fields and `file`. Answers `202` with its `id`; `409` while another runs |
| GET | `/export` | Everything of yours in Ryot's JSON format |

## Example

```sh
TOKEN=ikki_...
curl -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"lot":"manga","title":"外道外伝","creators":[{"name":"渡邊ダイスケ"}]}' \
  https://ikki.example.org/api/v1/items/custom
```

Titles are in the token owner's language: Japanese users get the official Japanese title as `title` and the source's title as `original_title`.

| Method | Path | |
|---|---|---|
| PUT | `/items/{id}/memo` | `{"text": "..."}` replaces your private memo about a work (up to 5000 characters, `""` removes it). `GET /items/{id}` and `GET /media` include `memo`; nobody else can see it |
| POST | `/items/{id}/next` | Moves on by one episode (to the next season after the last one), chapter or volume and answers the history entry; at the end it is completed. `{"counter": "chapter"}` chooses between `chapter` and `volume` of a manga. `409` when it is already completed |

| Method | Path | |
|---|---|---|
| GET | `/source-keys` | Administrators: the sources that need a key, and whether it is set. Values are never returned |
| PUT | `/source-keys/{id}` | Set one, e.g. `{"tmdb_access_token": "..."}`. It is tried first (422 if it does not work; 409 if the environment sets it) |
| DELETE | `/source-keys/{id}` | Remove a saved key |
