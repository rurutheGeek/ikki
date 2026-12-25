# Integrations

An administrator chooses the ones this server offers under **Settings → Plugins**. Then
everybody sets up their own in **Settings → Integrations**. Each one belongs to the user who created it.
Nothing runs in the background unless at least one fetching integration is enabled.
An integration that fails 5 runs in a row is paused, unless "Do not pause" is checked.
Works that ikki could not identify are listed in the run log and do not count as failures.

A history entry in ikki is one read- or watch-through. Updates move it forward
(episode, chapter) and complete it; they do not add an entry per episode.

## Fetching

Run every 10 minutes. Each run looks at what changed since the last successful run;
**Run now** looks at everything again.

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

An administrator chooses the platforms under **Settings → Plugins**, and everybody adds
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
