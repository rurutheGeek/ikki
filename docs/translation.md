# Translation into Japanese

ikki can show descriptions in Japanese to people whose language is Japanese.
The translation runs on your server, with no outside service and no key.

## Turning it on

An admin opens **Settings → Translation** and checks **Translate descriptions into Japanese**
(or sends `PATCH /api/v1/translation` with `{"enabled": true}`).

To fix it in the deployment instead, set `IKKI_TRANSLATION=on` (or `off`); the switch on the
page is then locked.

It is **off by default**. While it is off, ikki downloads nothing, keeps no model on disk
and runs nothing for it. Turning it off again deletes the downloaded model.

## What happens

1. ikki downloads [ZeroPoint-MT-en-ja-0.06B-v0.1](https://huggingface.co/ZeroPoint-AI/ZeroPoint-MT-en-ja-0.06B-v0.1)
   (about 71 MB) from Hugging Face into `IKKI_DATA_DIR/models/`. The files are pinned to one
   revision and checked against their SHA-256 before use.
2. In the background it translates the descriptions of stored works, the ones someone tracks first,
   and each new or changed description later. Texts that are already Japanese are left as they are.
3. A work page shows the Japanese description to readers whose language is Japanese, with the
   original folded underneath. The API returns it as `translations.ja` on `GET /api/v1/items/{id}`.

The model is a 61 M-parameter Transformer; ikki runs it in Go without cgo or ONNX Runtime.
A sentence takes about 0.3–0.6 s on one core. The weights are memory-mapped while there is
work and unmapped afterwards: expect about 25 MB of extra heap and up to about 80 MB of
file-backed memory during a run. If you limit the container's memory, leave room for that.

Machine translation makes mistakes, especially with names (the model card lists its known
weaknesses). The original is always one click away.

## Genres and tags

Genre and tag names are translated from a fixed list (`internal/i18n/genres/ja.tsv`) that covers
AniList's genres and tags, MangaUpdates' genres and IGDB's genres. This needs no model and is
always on for Japanese. Names that are not in the list are shown as they are.

## License

ZeroPoint-MT is © Progmate Inc. and licensed under Apache-2.0. It is not distributed with ikki.
