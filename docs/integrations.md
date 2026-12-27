# Integrations

An administrator chooses the ones this server offers under **Settings → Plugins**. Then
everybody sets up their own in **Settings → Integrations**. Each one belongs to the user who created it.
Nothing runs in the background unless at least one fetching integration is enabled.
An integration that fails 5 runs in a row is paused, unless "Do not pause" is checked.
Works that ikki could not identify are listed in the run log and do not count as failures.

A history entry in ikki is one read- or watch-through. Updates move it forward
(episode, chapter) and complete it; they do not add an entry per episode.

## Fetching

Run every 10 minutes; Steam, GOG and Epic Games once a day. Each run looks at what changed since the last successful run;
**Run now** looks at everything again.

**Experimental:** Kavita and Navidrome are tested with a stand-in for their API, not yet with
running servers.

### Kavita

- Server URL: e.g. `http://kavita:5000`
- API key: Kavita → User settings → API key / Auth keys

ikki reads every series you have started. A series is matched by the AniList,
MyAnimeList, Hardcover or Metron id Kavita has for it, then by AniList,
MyAnimeList, MangaUpdates, Hardcover, Open Library or Metron links in the series'
web links (ComicInfo `<Web>`), then by its exact title among works already in ikki.
Progress is pages read over all pages; the chapter is Kavita's "continue" chapter.

### Navidrome

- Server URL: e.g. `http://navidrome:4533`
- Username and password of your Navidrome account (the Subsonic API needs the password)

ikki records each song you played, once per day. Songs are matched to MusicBrainz
recordings by the MusicBrainz recording id in their tags (Picard writes it), or else
by exact title and artist (up to 30 lookups per run, MusicBrainz allows one request
per second). The first run looks at the last 30 days.

### Steam

The games you own go to the **Owned** collection. It is part of the plugin
[Steam](https://github.com/rurutheGeek/ikki-plugin-steam), which an administrator adds under
**Settings → Plugins → Browse** and allows.

- Steam Web API key: from <https://steamcommunity.com/dev/apikey>. Any domain name will do
- Steam ID or profile URL: e.g. `https://steamcommunity.com/id/name/`
- In Steam's privacy settings, **Game details** must be public

Every game is added once. One you delete, or take out of the collection, does not come
back, and neither does one you deleted before. History is not touched: having a game does
not mean having played it. Software, demos and soundtracks are left out.

With a key for IGDB a game is the one IGDB has for its number on Steam, so it is not there
twice when you added it from IGDB yourself. Games IGDB does not know, and all of them
without a key, come from Steam.

**Experimental:** tested with sample answers of Steam, not yet with an account.

### GOG and Epic Games

The same for the games you own there. Each is a plugin of its own
([GOG](https://github.com/rurutheGeek/ikki-plugin-gog), [Epic Games](https://github.com/rurutheGeek/ikki-plugin-epic)) that an administrator adds
under **Settings → Plugins → Browse** and allows.

1. Under **Settings → Integrations** choose the store and open **Log in to the service**
2. After the login, GOG opens an empty page: copy its address. Epic Games shows a page with an
   `authorizationCode`: copy that, or all of the page
3. Paste it into the form at once. The code works once and only for some minutes

**Experimental:** tested with sample answers of the stores, not yet with accounts.

Neither store has an interface for this that is open to others. The plugins log in the way
the stores' own apps do, as other open source launchers do, and this may stop working at any time.
ikki does not see your password, but what it stores (`ikki.db`, and so its backups) gives access
to your account at the store until the login ends. Deleting the integration deletes it here.

With a key for IGDB a game on GOG is found by its number and one on Epic Games by its name.
Without a key, only games that are in your library already, under the same title, are found.
What is not found is listed in the log of the run.

## Receiving (webhooks)

ikki shows a webhook URL for each. Keep it private.

**Experimental:** Jellyfin, Emby, Plex and Kodi are tested with sample payloads, not yet
with running servers. Please [report](https://github.com/rurutheGeek/ikki/issues) what does not work.

| Service | Setup |
|---|---|
| Jellyfin | Webhook plugin, "Generic Destination", notification types Playback Stop / Progress, send all properties |
| Emby | Settings → Webhooks, events Playback |
| Plex | Settings → Webhooks (Plex Pass) |
| Kodi | The Ryot Kodi add-on, pointed at the ikki webhook URL |
| Generic JSON | POST a Ryot export JSON body |

Movies and shows need a TMDB (or TVDB) id in the payload.

## Sending

### Radarr and Sonarr

**Experimental:** tested with a stand-in for their API, not yet with running servers.

When you add a movie (Radarr) or show (Sonarr) to a collection, ikki adds it there.
Find the quality profile id, root folder and tag ids in the network requests of the
Radarr/Sonarr settings pages (`/qualityProfile`, `/rootFolder`, `/tag`). Collections:
comma separated names; built-in ones can also be given as `watchlist`, `owned`, … Empty
means every collection. Shows need a TVDB id (TMDB provides it).

## Notifications

The bell shows new reviews of the works you follow and replies to your reviews, without any
platform. Which events count is under **Settings → Notifications**. New episodes, releases,
status changes and reminders are looked for only while somebody on the server has a platform
set up. The newest 200 are kept.

To get them elsewhere too, an administrator chooses the platforms under **Settings → Plugins**, and everybody adds
their own under **Settings → Notifications**. **Send test** shows the reason when a message
could not be sent.

### Email

ikki sends through an SMTP server that you have an account on; it is not a mail server
itself. For Gmail:

| Field | Value |
|---|---|
| SMTP server, port | `smtp.gmail.com`, `587` |
| SMTP user | The Gmail address |
| SMTP password | An [app password](https://support.google.com/accounts/answer/185833), not the one of the account |
| From | Empty for the address of the user |
| To | One or more addresses, separated by commas |

Port 465 is encrypted from the start; on the others ikki uses STARTTLS when the server
offers it. It does not send a password without encryption.
