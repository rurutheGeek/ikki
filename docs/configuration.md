# Configuration

ikki is configured with environment variables. Every variable also accepts a
`_FILE` suffix that points to a file holding the value (for Docker secrets),
for example `IKKI_TMDB_ACCESS_TOKEN_FILE=/run/secrets/tmdb`.

## Server

| Variable | Default | Meaning |
|---|---|---|
| `IKKI_LISTEN` | `:8000` | Address to listen on |
| `IKKI_DATA_DIR` | `./data` (`/data` in the image) | Where `ikki.db` is stored |
| `IKKI_BASE_URL` | `http://localhost:8000` | Public URL. Used for OIDC callbacks, webhook URLs and share links |
| `IKKI_DEFAULT_LANGUAGE` | `en` | The code of a language of the interface (`en`, `ja`), used before a user picks one |
| `IKKI_DISABLE_SIGNUP` | `false` | Only the first account can sign up; admins add the rest |
| `IKKI_TRANSLATION` | | `on` or `off` fixes [translation into Japanese](translation.md); empty leaves it to **Settings → Translation** |
| `IKKI_PLUGIN_LIST` | | Address of another list for **Settings → Plugins → Browse**; empty for [the one of ikki](plugins.md#installing) |
| `IKKI_DISABLE_LOCAL_AUTH` | `false` | Turn off name/password login and sign-up (use OIDC only). The first person to sign in through OIDC becomes the admin |
| `IKKI_SECURE_COOKIES` | `true` when the base URL is https | Mark cookies Secure |
| `GOMEMLIMIT` | `64MiB` | Soft memory limit for the Go runtime |

## Data directory

The image runs as user 65532. A named volume, as in the README, works as it is.
To use a folder of your own, give it to that user first; Docker would otherwise
create it for root and ikki could not write to it:

```sh
mkdir data
sudo chown 65532:65532 data
```

Then mount it with `volumes: ["./data:/data"]`.

To run the server side of [plugins](plugins.md), the program `ikki-plugin` has to be in the
same folder as `ikki`. The image has both.

Plugins you install are in `plugins/` in this directory. A backup of the
database has what they stored, but not their files.

### Restoring a backup

With `backup.db` in the current directory:

```sh
docker compose stop ikki
docker run --rm --volumes-from "$(docker compose ps -aq ikki)" -v "$PWD:/from:ro" alpine sh -c \
  'rm -f /data/ikki.db-wal /data/ikki.db-shm && cp /from/backup.db /data/ikki.db && chown 65532:65532 /data/ikki.db'
docker compose start ikki
```

Without Docker, stop ikki, delete `ikki.db-wal` and `ikki.db-shm` if they are
there, and put the backup in place of `ikki.db`.

### Going back to an older version

An update that changes the database first copies it to `ikki-before-NNNN.db` in the
data directory, where `NNNN` is the number of the change. If the copy cannot be made,
ikki stops and the database stays as it was.

ikki 0.1.28 and later do not start on a database that a newer version has changed. To go
back, take the copy out, set the older version in the compose file, and restore the copy
as above. Records made after the update are not in it.

```sh
docker compose cp ikki:/data/ikki-before-NNNN.db backup.db
```

ikki never deletes these copies. Once the new version works for you, you can.

## Passkeys and authenticator apps

With name and password logins, everyone can protect their account under
**Settings → Login protection**. Nothing needs to be configured.

- **Authenticator app** (TOTP): after the password, ikki asks for the six-digit
  code. Ten recovery codes are shown once; each works once, without the app.
  Five wrong answers send you back to the password, and ten wrong app codes
  within a day stop app codes for that account for 24 hours (recovery codes
  keep working).
- **Passkeys**: log in with the device's fingerprint, face or PIN instead of a
  password. Browsers only offer this when `IKKI_BASE_URL` is `https://` with a
  host name (or `http://localhost`); a bare IP address does not work. Passkeys
  belong to that host name, so changing it means registering them again.

If someone forgets the password, an administrator sets a new one under
**Settings → Users**. For the administrator themselves:

```sh
ikki user reset-password -name alice -password 'a new password'
# in Docker: docker compose exec ikki /ikki user reset-password -name alice -password 'a new password'
```

This logs the account out everywhere. After five wrong passwords the name is locked
for 15 minutes; restarting ikki lifts that.

If someone loses both the app and the codes, an administrator removes the
protection under **Settings → Users**. For the administrator themselves:

```sh
ikki user reset-protection -name alice
# in Docker: docker compose exec ikki /ikki user reset-protection -name alice
```

With OpenID Connect the identity provider does all of this; set
`IKKI_DISABLE_LOCAL_AUTH=true` and these pages disappear.

## OpenID Connect

| Variable | Meaning |
|---|---|
| `IKKI_OIDC_ISSUER` | Issuer URL, e.g. `https://auth.example.com/application/o/ikki/` |
| `IKKI_OIDC_CLIENT_ID` | Client ID |
| `IKKI_OIDC_CLIENT_SECRET` | Client secret |
| `IKKI_OIDC_BUTTON_LABEL` | Text of the login button |
| `IKKI_OIDC_AUTO_CREATE_USERS` | Create an account on first OIDC login (default `true`) |

Redirect URI to register at the identity provider: `<IKKI_BASE_URL>/auth/oidc/callback`.

## Media sources

A source is turned on when its key is set. Sources without keys are always on.

A key can be set with the variables below, or by an administrator under
**Settings → Sources**, which needs no restart. The environment wins: a source
with any of its variables set cannot be changed there. Keys entered on the page
are stored in `ikki.db` (and so in its backups) and are never shown again. A
new key is tried with one search before it is saved.

TMDB requires its logo and notice in an application that uses it; ikki shows
both under **Settings → Credits**.

| Kind | Source | Variables |
|---|---|---|
| Anime, manga | AniList | none. `IKKI_ANILIST_PREFERRED_TITLE` = `romaji` (default), `english` or `native` |
| Anime, manga | MyAnimeList | `IKKI_MAL_CLIENT_ID` |
| Manga | MangaUpdates | none |
| Video games | IGDB | `IKKI_IGDB_CLIENT_ID`, `IKKI_IGDB_CLIENT_SECRET` (a Twitch developer application) |
| Video games | Giant Bomb | `IKKI_GIANT_BOMB_API_KEY` |
| Movies, shows | TMDB | `IKKI_TMDB_ACCESS_TOKEN` (API read access token), `IKKI_TMDB_LOCALE` (default `ja-JP` when `IKKI_DEFAULT_LANGUAGE` is `ja`, else `en-US`) |
| Movies, shows | TVDB | `IKKI_TVDB_API_KEY` |
| Books | Open Library | none |
| Books | Google Books | `IKKI_GOOGLE_BOOKS_API_KEY` |
| Books | Hardcover | `IKKI_HARDCOVER_API_KEY` |
| Audiobooks | Audible | none. `IKKI_AUDIBLE_LOCALE` (default `us`) |
| Podcasts | iTunes | none. `IKKI_ITUNES_LOCALE` (default `en_us`) |
| Podcasts | Listen Notes | `IKKI_LISTENNOTES_API_KEY` |
| Music | MusicBrainz | none |
| Music | Spotify | `IKKI_SPOTIFY_CLIENT_ID`, `IKKI_SPOTIFY_CLIENT_SECRET` |
| Music | YouTube Music | none |
| Comics | Metron | `IKKI_METRON_USERNAME`, `IKKI_METRON_PASSWORD` |
| Visual novels | VNDB | none |

Authors, studios and game companies can be followed on their pages (AniList, IGDB, TMDB and
MangaUpdates). ikki looks for their new works once a week, lists what is to come under
**Following**, and tells you about new ones. Games without a release date are not told until
they have one, because IGDB adds old games without a date all the time.

Works that no source has can be added by hand from any media page.

Cards show how much of an anime, a manga or a show is out and whether it is
finished. Works in someone's library that still go on are fetched again once a
week for this. AniList and MyAnimeList do not count the volumes of a manga while
it goes on, so ikki looks the work up on MangaUpdates by its title, author and
year, and shows no count when it is not sure that it found the same work.

## Commands

```
ikki serve                                   # default
ikki user create -name NAME -password PASS [-admin]
ikki user reset-password -name NAME -password PASS
ikki user reset-protection -name NAME        # remove the authenticator app and passkeys
ikki backup /path/to/backup.db               # consistent copy while the server runs
ikki health                                  # exit 0 if the local server answers
ikki version
```
