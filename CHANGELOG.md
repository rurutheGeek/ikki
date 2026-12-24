# Changelog

What changed for people who run or use ikki. Versions follow `0.1.N`; a version that
changes the database says so.

## 0.1.28 — 2026-12-24

- The database is copied to `ikki-before-NNNN.db` in the data directory before an update changes it.
  Without room for the copy, ikki stops and the database stays as it was.
- ikki refuses to start on a database that a newer version has changed, instead of writing to it.
  This protects from 0.1.28 on; older versions do not check.
- `ikki user reset-password` for an administrator who forgot the password.
- The settings page shows the running version.
- The compose file in the README uses the newest version (`latest`) instead of the newest commit (`main`).

## 0.1.27 — 2026-12-23

- Friends' ratings on every card and on a work's page, and a page for each person.
- Rating, state, progress and lists are saved in place on a work's page; “+1” on the home page.
- One search box (`/`) for your own works and every kind at once.
- Messages, errors and forms no longer move the page.
- API: `POST /items/{id}/next`, `GET /users/{id}/ratings`, `GET /media` for every kind.
- Fixed: the height of empty stars, genre names in the statistics, a reply box wider than a phone.

## 0.1.26 — 2026-12-23

- Fixed: with a new Docker volume, ikki stopped with “unable to open database file”.
- A data directory that cannot be written to is reported with the way to fix it.

## 0.1.25 — 2026-12-23

- The quick menu works on search results that have no record yet.

## 0.1.23, 0.1.24 — 2026-12-22

- A new icon, also for the home screen of iPhones.

## 0.1.22 — 2026-12-22

- Passkeys, and authenticator-app codes with recovery codes, for password logins. *Changes the database.*

## 0.1.21 — 2026-12-22

- Keys of the media sources can be entered under **Settings → Sources**, without a restart.
- A credits page names the sources in use.

## 0.1.20 — 2026-12-22

- The side menu can be resized and closed (Ctrl+B, ⌘B), and each person chooses what it lists.

## 0.1.19 — 2026-12-22

- Fixed: the question before deleting came up twice. It is now a dialog of the page.

## 0.1.17, 0.1.18 — 2026-12-22

- Fixed: works on hold were listed as in progress. *Changes the database.*

## 0.1.16 — 2026-12-22

- Private memos on works. *Changes the database.*

## 0.1.13 – 0.1.15 — 2026-12-22

- A quick menu on cards (right click or long press) with one step of undo.
- Games are tracked by play time; hours can be entered as launchers show them (`4.1`).
- Fixed: changing the state erased the time, platform and service.

## 0.1.12 — 2026-12-22

- Official Japanese titles for people who use Japanese. *Changes the database.*

## 0.1.5 – 0.1.11 — 2026-12-22

- Take a work out of your library, with your records of it.
- Reviews show how far the reviewer got.
- Page numbers, lists on cards, sorting by time spent, time entered as hours and minutes.

## 0.1.4 — 2026-12-20

- Fixed: large imports lost works when a source was busy. They wait and resume.

## 0.1.3 — 2026-12-18

- Translation of descriptions into Japanese on the server, off by default. *Changes the database.*

## 0.1.0 – 0.1.2 — 2026-12-18

- First versions, with a JSON API that covers what the pages can do.
