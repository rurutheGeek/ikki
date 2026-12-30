# Plugins

A plugin adds something ikki does not have. It is a folder with a description and up to two
scripts:

- **Kinds of works** (`plugin.json` alone): restaurants, board games or whatever else is worth
  a rating, with fields and words of their own. Everybody turns this on for themselves under
  **Settings → Plugins**.
- **In the browser** (`main.js`, `style.css`): a page of its own in the side menu, a section
  on the home page, a tab on every work, an entry in the quick menu, or another look.
  This too is turned on by everybody for themselves.
- **On the server** (`server.js`): a source of works, an integration, an importer, a
  notification platform, or functions for its own script. An administrator allows this once,
  for everyone.

Plugins you add are off at first, and a plugin that nobody uses costs the server nothing: a `server.js`
runs in a process of its own (about 15 MB of memory) that starts when it is needed and ends
after a minute without use.

Parts of ikki itself are turned on and off in the same place. They are written in Go, so
they start no process of their own:

| | Turned on by | At first |
|---|---|---|
| Genres, calendar, statistics, comparing ratings | Everybody for themselves | On |
| [Integrations](integrations.md): Kavita, Navidrome, Jellyfin, Emby, Plex, Kodi, Radarr, Sonarr, generic JSON | An administrator, for everyone | Off |
| [Notifications](integrations.md#notifications): Discord, ntfy, Gotify, Apprise, Pushbullet, Pushover, Pushsafer, Telegram, email | An administrator, for everyone | Off |

Turning an integration or a platform off keeps what people set up with it, and it rests
until it is on again. What was set up before the update to this version stays on.

## Installing

**Settings → Plugins → Browse** shows the plugins on [a list](https://github.com/rurutheGeek/ikki-plugins)
that anybody can add theirs to. The ones marked **Official** are made by ikki's developer:

| Plugin | What it does |
|---|---|
| [GOG](https://github.com/rurutheGeek/ikki-plugin-gog) | Adds the games you own on GOG |
| [Epic Games](https://github.com/rurutheGeek/ikki-plugin-epic) | Adds the games you own on the Epic Games Store |
| [Steam](https://github.com/rurutheGeek/ikki-plugin-steam) | Games from the Steam store, without a key, and the games you own there |
| [Restaurants](https://github.com/rurutheGeek/ikki-plugin-restaurants) | Restaurants, cafes and bars as a kind of works, with what you ordered and its price. Needs ikki 0.3.0 |
| [Fitness](https://github.com/rurutheGeek/ikki-plugin-fitness) | Workouts, templates, exercises and measurements. Takes over those of Ryot |
| [Recommendations](https://github.com/rurutheGeek/ikki-plugin-recommendations) | Works you may like, from what you rated well and from what others on the server rated well |

Steam, Fitness and Recommendations were part of ikki before 0.2.0. After an update add them
here once; what was turned on and what they stored is still there. Steam asks to be allowed
again, because it talks to one more address now.

The parts of ikki that are turned on and off are on that page too, below the ones to add.

ikki reads the list and the version of each plugin on it from GitHub when an administrator
opens that page, and at no other time.
`IKKI_PLUGIN_LIST` is the address of another list to use instead. Being on the list does not
mean that every version of a plugin was looked at.

For any other plugin, an administrator enters the address of a public repository on
GitHub, such as `https://github.com/owner/name`. A branch, a tag or a folder works too:
`https://github.com/owner/name/tree/main/folder`. **Update** on the plugin's page gets the
newest version from there; ikki never does that by itself. A zip file is the other way, and
adding one with the same `id` again updates the plugin.

The files go to `plugins/<id>/` in the data directory, and a folder put there by hand works
just as well; opening the settings page finds it without a restart.

After adding a plugin you see what it brings and where it runs. **In the browser, a plugin
can do whatever the person who turned it on can do in ikki**, administrators included.
Install only plugins you trust.

The part on the server is limited, and runs only after an administrator allowed it:

| | |
|---|---|
| Connections | Only to the hosts that `plugin.json` lists, which you see before you allow it, and to addresses that you or the user of an integration fill in. An update that lists more hosts has to be allowed again |
| Your own network | Only the addresses an administrator enters on the plugin's page. A name or redirect that leads there is refused as well |
| Data | Its own, and what a function is given. Not the database, files, environment variables or the keys of other sources |
| Memory, time | 128 MB, and 10 seconds of computing at a stretch. Beyond that its process is stopped; ikki goes on |

If a plugin breaks a page, go to `/settings/plugins` and turn it off: no plugin runs
there.

What a plugin stores is in `ikki.db`, and so in every backup. Its files are not: keep the
zip, or copy the `plugins` folder too. Deleting a plugin keeps what it stored, for when it
is installed again.

## Making one

### A kind of works

A plugin for board games. It has no script:

`plugin.json`

```json
{
  "id": "boardgames",
  "name": {"en": "Board games", "ja": "ボードゲーム"},
  "version": "1.0.0",
  "author": "you",
  "api": 1,
  "lots": [{
    "id": "board_game",
    "name": {"en": "Board games", "ja": "ボードゲーム"},
    "icon": "category",
    "states": ["completed"],
    "parts": ["release_date", "creators", "owned", "time_spent"],
    "fields": [{"name": "players", "label": {"en": "Players", "ja": "人数"}}],
    "entry_fields": [{"name": "winner", "label": {"en": "Winner", "ja": "勝者"}}],
    "words": {
      "completed": {"en": "Played", "ja": "遊んだ"},
      "add_entry": {"en": "Add a game", "ja": "対戦を記録"},
      "finished_on": {"en": "Date", "ja": "遊んだ日"}
    }
  }]
}
```

Whoever turns it on has Board games in the menu, with a list, ratings, reviews, collections
and statistics like the kinds ikki has itself. Works are added by hand, or found by a source
in the plugin's [`server.js`](#serverjs) that has `board_game` among its `lots`. See
[Kinds of works](#kinds-of-works) for all of it.

### In the browser

A plugin that counts how often you open its page:

`plugin.json`

```json
{
  "id": "visits",
  "name": {"en": "Visits", "ja": "訪問回数"},
  "version": "1.0.0",
  "author": "you",
  "api": 1,
  "pages": [{"id": "main", "title": {"en": "Visits", "ja": "訪問回数"}, "icon": "chart-bar"}]
}
```

`main.js`

```js
export default function (ikki) {
  ikki.page("main", async (el) => {
    const count = ((await ikki.data.get("count")) || 0) + 1;
    await ikki.data.set("count", count);
    el.textContent = count;
  });
}
```

Put both in `plugins/visits/` in the data directory, open **Settings → Plugins**, and turn
it on. Changed files are used from the next page load.

### On the server

A plugin that adds a source of works:

`plugin.json`

```json
{
  "id": "shelf",
  "name": "Shelf",
  "version": "1.0.0",
  "api": 1,
  "hosts": ["api.shelf.example"],
  "settings": [{"name": "api_key", "label": "API key", "type": "password", "required": true}],
  "sources": [{"id": "shelf", "name": "Shelf", "site": "https://shelf.example", "lots": ["book"]}]
}
```

`server.js`

```js
const get = (path) => ikki.json("https://api.shelf.example" + path, { headers: { "X-Key": ikki.settings.api_key } });

ikki.source("shelf", {
  async search({ lot, query, page }) {
    const answer = await get(`/books?${new URLSearchParams({ q: query, page })}`);
    return { items: answer.books.map((b) => ({ identifier: String(b.id), title: b.title, image: b.cover })), has_next: answer.more };
  },
  async details({ lot, identifier }) {
    const b = await get("/books/" + identifier);
    return { title: b.title, description: ikki.text(b.about), images: [b.cover], genres: b.genres, specifics: { pages: b.pages } };
  },
});
```

An administrator enters the key and allows it, and Shelf is in the search for books.

To share a plugin, put its folder in a public repository on GitHub, with `plugin.json` at
the top. To have it under **Browse**, open a pull request in
[ikki-plugins](https://github.com/rurutheGeek/ikki-plugins), which only holds the list.
People get what is in your repository when they add or update the plugin; the list needs no
change for a new version. [Recommendations](https://github.com/rurutheGeek/ikki-plugin-recommendations) is a small
example for the browser, [Fitness](https://github.com/rurutheGeek/ikki-plugin-fitness) a large one, and
[Steam](https://github.com/rurutheGeek/ikki-plugin-steam) one for the server.

### plugin.json

| Field | Meaning |
|---|---|
| `id` | Lowercase letters, digits and hyphens. Also the name of the folder. Required |
| `name` | Shown in the settings. Required |
| `version` | Any text. Required |
| `api` | The version of this interface the plugin was made for: `1`. Required |
| `author`, `homepage` | Shown in the settings |
| `pages` | Pages in the side menu, at `/p/<plugin>/<page>`. `icon` is the name of one of [ikki's icons](../internal/web/icons) or an `.svg` file of the plugin |
| `home` | Sections at the end of the home page. `page` names the page that "See all" opens |
| `item_tabs` | Tabs on the page of every work |
| `quick_actions` | Entries in the quick menu of every card |
| `lots` | Kinds of works, see [below](#kinds-of-works) |
| `records` | What of the stored data belongs into **Settings → Import and export**, see [below](#records) |

Each of `pages`, `home`, `item_tabs` and `quick_actions` is a list of entries with an `id` and a `title`. Names and titles are either one text
or one for each language: `{"en": "Notes", "ja": "メモ"}`. They are declared here so that
the page has its final layout before the script runs.

What `server.js` adds is declared too:

| Field | Meaning |
|---|---|
| `hosts` | Where it connects to: `api.example.com`, `*.example.com` for everything below it, or `example.com:8443` for a port other than 80 and 443 |
| `settings` | What an administrator fills in, for `ikki.settings` |
| `sources` | Sources of works. `lots` are the kinds: `anime`, `manga`, `video_game`, `movie`, `show`, `book`, `audio_book`, `podcast`, `music`, `comic_book`, `visual_novel`, and those the plugin itself adds. `site` is linked from the page of credits |
| `integrations` | Each user sets these up under **Settings → Integrations**. `kind` is `sink` (receives webhooks), `yank` (fetches every 10 minutes, or less often with `every`, in minutes) or `push` (is told what the user does). `login` is for a `yank` whose user [logs in](#logging-in) first |
| `importers` | Under **Settings → Import and export** |
| `notifications` | Platforms under **Settings → Notifications** |

Each entry of the last four has an `id` of lowercase letters, digits, `-` and `_`, and a
`name`. Works, integrations and notifications are stored under the `id`, so never change it.
It must not be one ikki has already.

The last three have `fields` for the user, in the same form as `settings`: `name`, `label`,
`required`, and a `type`: `text` (the default), `password`, `url` or `number`; also `checkbox`
(settings and integrations; `"on"` when checked) and `file` (one, for importers). The script
may connect to an address filled into a `url`.

A plugin needs at least one of `main.js`, `style.css`, `server.js` and `lots`. `style.css` is loaded on every page; a
theme needs nothing else. Colors are CSS variables such as `--primary` and `--bg`, at the
top of [`app.css`](../internal/web/static/app.css).

### Kinds of works

Each entry of `lots` has:

| Field | Meaning |
|---|---|
| `id` | Lowercase letters, digits and `_`, and not one of ikki's kinds. Works are stored under it, so never change it. Required |
| `name` | Required |
| `icon` | As for `pages` |
| `states` | Which of `in_progress`, `completed`, `on_a_hold` and `dropped` an entry of the history can have. All of them when left out. With only one the form does not ask |
| `parts` | What works and entries of this kind have besides a title, description, image and genres: `release_date`, `creators`, `start_date`, `progress` (percent), `time_spent`, `watched_on` (a place or service), `owned` (the Owned collection). None when left out |
| `fields` | Fields of a work |
| `entry_fields` | Fields of an entry of the history |
| `card` | The `name` of the field that cards show |
| `genres` | The names of genres in each language, so that they can be typed and are shown in any of them. With this the list has a filter by genre |
| `words` | What this kind calls differently |

A field has a `name` (lowercase letters, digits and `_`), a `label` and a `type`:

| `type` | |
|---|---|
| `text` | The default |
| `number` | `unit` is written after it, such as `{"en": " min", "ja": "分"}` |
| `url` | Shown as a link |
| `date` | |
| `rows` | For `entry_fields`: a table with as many rows as needed. `columns` are its fields. The first number among them is added up |

`link` makes a text, a number or a date a link: an https address in which `{value}` and
`{title}` are replaced by the value and the title of the work. What is in `entry_fields` is
for the user alone, unless the field has `"shared": true`: then others see it with a review
they can see.

`words` replaces `in_progress`, `completed`, `on_a_hold`, `dropped`, `unseen` (the states),
`watchlist`, `owned` (the collections), `title`, `creators`, `release_date`, `add_entry` (the
button), `started_on`, `finished_on`, `watched_on`, `time_spent`, and the orders of the list
`by_title`, `by_times`, `by_time_spent` and `by_release_date`.

No script runs for a kind, so an administrator does not have to allow it. When the plugin is
removed, the works and what people recorded stay, and are complete again once it is back.
A field that a new version no longer declares is dropped when its work or entry is saved the
next time.

[Restaurants](https://github.com/rurutheGeek/ikki-plugin-restaurants) is an example with a
source and rows.

### Records

A list of `name` and `key`, such as `{"name": "workouts", "key": "details.id"}`. The export
then has a list `workouts` with everything that is stored under keys that start with
`workouts:`. An import stores each entry of such a list under `workouts:` and the entry's own
id, which is found at `key`, and turns the plugin on for that user. What is already stored
under the same key stays. A list that no installed plugin declares is left out, and the result
of the import says so. An id that does not fit into a key is replaced by its hash, so
read the id from the entry, not from the key. A time is written in UTC.

### main.js

A JavaScript module, loaded on every page. Its default export is called with one object:

| | |
|---|---|
| `ikki.page(id, render)` | Fills a page. `render(el, {path, query})` gets an empty element, what follows the page's address, and the `URLSearchParams` |
| `ikki.home(id, render)` | Fills a section of the home page |
| `ikki.itemTab(id, render)` | Fills a tab. `render(el, {item})` gets the ID of the work |
| `ikki.quickAction(id, run)` | Runs when the entry is chosen: `run({item, title})` |
| `ikki.api(method, path, body)` | Calls the [JSON API](api.md) as the user, e.g. `ikki.api("GET", "/media?lot=anime")`. Throws an error with a `status` when it fails |
| `ikki.call(name, args)` | Runs a method of the plugin's `server.js` and answers its result |
| `ikki.data.get(key)`, `.set(key, value)`, `.delete(key)`, `.all(prefix)` | What the plugin stores for the user: any JSON up to 1 MB for each key. `get` answers `null` when there is nothing; `all` answers an object of the keys that start with the prefix, or of every key without one |
| `ikki.cards(ids)` | The cards of works (at most 100), as elements, with their ratings and quick menu |
| `ikki.say(message, undo)` | A short message at the bottom. With the function `undo` it has an Undo button. An empty message says that saving failed |
| `ikki.t(texts)` | The text in the user's language, from `{"en": "...", "ja": "..."}` |
| `ikki.lang`, `ikki.user`, `ikki.lots`, `ikki.version` | The language; `id`, `name`, `admin` and `review_scale` of the user; the kinds of works they use (`id`, `name`); the version of ikki |

`render` runs when the element comes into view, so a tab nobody opens asks for nothing.
Import other files of the plugin with relative paths (`import { x } from "./x.js"`).

The script shares the page with ikki and can change anything on it. Only what is on this
page is kept stable, though; the rest may change with any update.

### server.js

A plain script, not a module, with the global `ikki`. It runs from its start when the plugin
is first used, and may end at any time when it is not: keep what must last in `ikki.data`.
It is one file; put libraries into it with a bundler. The language is modern JavaScript
without `import`.

Every function gets one object and answers a value or a promise. Fields that you leave out
are empty.

**`ikki.source(id, {search, details, group, person})`**

| | Gets | Answers |
|---|---|---|
| `search` | `lot`, `query`, `page` (from 1) | `{items, total, has_next}`. An item has `identifier` and `title` (required, text), `title_ja`, `image`, `publish_year`, `note` (a short text that tells items with the same title apart) |
| `details` | `lot`, `identifier` | A work, or `null` when there is none |
| `group` | `lot`, `identifier` | A series: `title`, `description`, `images`, `source_url`, `items`. Optional |
| `person` | `identifier` | `name`, `description`, `gender`, `birth_date`, `death_date`, `place`, `website`, `images`, `source_url`, `works` (`{item, role, character, release, upcoming, minor}`, see below), `undated`. Optional |

A work has a `title` (required), `title_ja`, `original_title`, `description` (plain text),
`publish_year`, `publish_date` (`2026-01-31`), `production_status`, `provider_rating` (0 to
100), `is_nsfw`, `original_language`, `source_url`, `images` (the poster first), `genres`
(in English, so that they match those of other sources), `people` (`{identifier, name, role,
character, image}`, for people with a page), `free_creators` (`{name, role}`, for the others),
`groups` (`{identifier, title, part}`), `suggestions` (items), `external_ids`, and
`specifics`, which depend on the kind:

| Kind | `specifics` |
|---|---|
| Anime | `episodes`, `airing_schedule` (`{episode, airing_at}`) |
| Manga, comics | `chapters`, `volumes`; comics also `pages` |
| Books | `pages` |
| Movies, audiobooks, music | `runtime` (minutes); music also `album`, `by_various_artists` |
| Games | `platforms`, `time_to_beat` (`{hastily, normally, completely}`, minutes) |
| Shows | `seasons` (`{number, name, publish_date, image, episodes: [{number, name, publish_date, runtime, image, overview}]}`) |
| Podcasts | `total_podcast_episodes`, `podcast_episodes` (`{number, id, title, publish_date, runtime, overview, image}`) |
| Visual novels | `length` (minutes) |
| Kinds of a plugin | `fields` (`{name: value}`) |

Cards show how much is out from `production_status` and `specifics`. The states ikki knows are
`finished`, `ongoing`, `hiatus`, `cancelled`, `upcoming`, `in production` and `released`; any other
is shown as it is. The `volumes` of a manga that is `ongoing` or on `hiatus` are those out so far.
For anime, `airing_schedule` lists the episodes to come.

People and companies can be followed. ikki asks for `person` once a week and tells the followers
about works that are to come or came out in the last 90 days: those with a `release` (`2027`,
`2027-03` or `2027-03-18`) or with `upcoming: true`, unless they are `minor` (an edition, a small
part). Set `undated: true` when the list is complete but has no dates; then whatever was not in it
before is new.

**`ikki.integration(id, run)`**

| Kind | Gets | Answers |
|---|---|---|
| `sink` | `settings` (what the user filled in), `body` (text), `headers`, `query` | A list of progress, empty when the request is about something else |
| `yank` | `settings`, `since` (the time of the last success, or `null`) | A list of progress |
| `push` | `settings`, `event`: `kind` (`collection_add` or `completed`), `collection`, `collection_system`, `metadata` (`lot`, `source`, `identifier`, `title`, `external_ids`, `season`, `episode`) | Nothing |

An entry of the list of progress has `lot`, `source` (of ikki's or a plugin's, such as `tmdb`),
`identifier`, `title`, `progress` (percent), and where it applies `season`, `episode`,
`chapter`, `volume`, `podcast_episode`. `overall: true` means that `progress` is through the
whole work rather than the episode or chapter. `owned_only: true` adds the work to the Owned
collection and records nothing. `watched_on` names the app. For an episode of which only its
own IDs are known, leave out `identifier` and give the show's name as `title` and
`episode_ids` (`{tvdb, imdb, tmdb}`).

#### Logging in

Some services have no key to fill in, only a login on their site that ends with a code. Put
the address of that login into `login` in `plugin.json`, and a field of the type `code` into
`fields`. The form then has a button that opens the address. `ikki.integration` gets two
functions:

```js
ikki.integration("shelf_sync", {
  async login({ settings }) {           // when somebody sets it up
    const { refresh_token } = await exchange(settings.code);
    return { refresh_token };           // the session; an error is shown in the form
  },
  async run({ settings, since, session, keep }) {
    const { access_token, refresh_token } = await refresh(session.refresh_token);
    await keep({ refresh_token });      // the session from now on
    // …
  },
});
```

A `code` is given to `login` only and not stored. The session is any JSON up to 64 KB. It is
stored with the integration, is shown nowhere, and goes when the integration is deleted. Runs
with a session do not overlap. [GOG](https://github.com/rurutheGeek/ikki-plugin-gog) is an example.

For a game somebody owns, `store_ids` has its number in the store: `{"steam": "620"}`, or
`gog` or `epic`. ikki looks it up on IGDB and adds it to the Owned collection, once: list all
games every time. `source` and `identifier` are for games IGDB does not have. Without them a
game whose number IGDB does not know is looked up by its exact `title`, and logged as not
found when no game or several games have it.

**`ikki.importer(id, run)`** gets `settings` and `file` (`await file.text()` or
`await file.arrayBuffer()`, at most 10 MB) and answers the same document as **Settings →
Import and export** writes: `{metadata: [{lot, source, identifier, source_id, reviews,
seen_history, collections}]}`, where `source_id` is the title, ratings are 0 to 100 and times
are those of a JavaScript `Date`.

**`ikki.notification(id, send)`** gets `settings`, `title` and `message`.

**`ikki.method(name, run)`** is for the plugin's own script (`ikki.call`) and the
[API](api.md). It gets the arguments, and as a second object `user` (`id`, `name`, `admin`,
`lang`) and `data`, which is what `ikki.data` is for that user in the browser.

An error that a function throws is shown or logged. With a `status` it means what it does in
HTTP: `404` that there is no such thing, `429` that ikki should try again later (after
`retry_after` seconds).

| | |
|---|---|
| `ikki.json(url, {method, headers, body})` | Fetches and reads JSON. A `body` that is an object is sent as JSON, with `POST`. Throws an error with a `status` when the answer is not a success |
| `ikki.settings` | What the administrator filled in, by name |
| `ikki.data.get(key)`, `.set(key, value)`, `.delete(key)`, `.all(prefix)` | What the plugin stores for itself, such as a token |
| `ikki.text(html)` | The text of some HTML |
| `ikki.hash(algorithm, data, key)` | `md5`, `sha1`, `sha256` or `sha512` in hexadecimal; with a `key`, the HMAC |
| `ikki.lang`, `ikki.version` | The default language of the server; the version of ikki |

Of the web platform there are `fetch` (answers of at most 10 MB; `status`, `ok`, `url`,
`headers`, `text()`, `json()`, `arrayBuffer()`), `URL`, `URLSearchParams`, `Headers`,
`TextEncoder`, `TextDecoder`, `setTimeout`, `clearTimeout`, `atob`, `btoa` and `console`,
which writes to ikki's log. There are no files, no processes and no `require`.

A changed `server.js` is used from the next call, a changed `plugin.json` after opening the
settings page.
