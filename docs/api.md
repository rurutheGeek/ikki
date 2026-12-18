# JSON API

Base path: `/api/v1`. Create a token in **Settings → Sharing and API** and send it as
`Authorization: Bearer <token>`. Ratings are always 0–100 in the API, whatever scale
the user shows in the interface.

| Method | Path | Description |
|---|---|---|
| GET | `/me` | Current user, enabled kinds and sources |
| GET | `/search?lot=anime&q=frieren[&source=anilist][&page=1]` | Search a source |
| POST | `/items` | Store a search result. Body: `{"lot","source","identifier","title"}`. Returns the item with its `id` |
| GET | `/items/{id}` | Item details, your history and everyone's visible reviews |
| POST | `/items/{id}/seen` | Add a history entry. Body: `{"state":"completed","progress":100,"started_on","finished_on","extra":{"season","episode","chapter","volume"}}` |
| GET | `/media?lot=anime[&state=in_progress][&q=][&sort=][&order=asc][&limit=][&offset=]` | Your works of one kind |
| POST | `/reviews` | Create or update a review. Body: `{"id"?, "entity_lot":"metadata","entity_id","rating":80,"text","is_spoiler","visibility":"public"}` |
| GET | `/activity[?limit=&offset=]` | Newest reviews visible to you |
| GET | `/collections` | Your collections and the ones you collaborate on |
| POST | `/collections/{id}/items` | Body: `{"entity_lot":"metadata","entity_id","information":{}}` |
| GET | `/export` | Full export in Ryot's JSON format |

`lot` is one of `anime`, `manga`, `video_game`, `movie`, `show`, `book`, `audio_book`,
`podcast`, `music`, `comic_book`, `visual_novel`.
