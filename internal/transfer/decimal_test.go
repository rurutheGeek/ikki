package transfer

import (
	"encoding/json"
	"strings"
	"testing"
)

// TR-2: the shape Ryot writes (decimals as strings, field names from Ryot's
// ImportOrExportMetadataItem, ImportOrExportItemRating and
// CollectionToEntityDetails).
const ryotExport = `{
 "metadata": [{
  "lot": "anime", "source_id": "Frieren", "identifier": "154587", "source": "anilist",
  "seen_history": [
   {"state": "in_progress", "progress": "42.5", "manga_chapter_number": "12.5", "manual_time_spent": "5400"},
   {"state": "completed", "progress": "100", "ended_on": "2024-03-22T00:00:00Z", "anime_episode_number": 28}
  ],
  "reviews": [{"rating": "85.00", "review": {"text": "Great", "spoiler": false, "visibility": "public", "date": "2024-03-22T10:00:00Z"},
               "comments": [{"id": "c1", "text": "agree", "created_on": "2024-03-23T00:00:00Z", "liked_by": [], "user": {"id": "u2", "name": "aibou"}}]},
              {"rating": 70}],
  "collections": [{"rank": "1", "collection_id": "col_1", "collection_name": "Completed", "created_on": "2024-03-22T00:00:00Z",
                   "creator_user_id": "u1", "last_updated_on": "2024-03-22T00:00:00Z"}]
 }]
}`

func TestReadRyotDecimals(t *testing.T) {
	var ex CompleteExport
	if err := json.Unmarshal([]byte(ryotExport), &ex); err != nil {
		t.Fatal(err)
	}
	m := ex.Metadata[0]
	if *m.SeenHistory[0].Progress != 100 || *m.SeenHistory[1].Progress != 42.5 ||
		*m.SeenHistory[1].MangaChapterNumber != 12.5 || *m.SeenHistory[1].ManualTimeSpent != 90 {
		t.Fatalf("seen = %+v", m.SeenHistory)
	}
	if *m.SeenHistory[0].AnimeEpisodeNumber != 28 || m.SeenHistory[0].State != "completed" {
		t.Fatal("other seen fields lost")
	}
	if *m.Reviews[0].Rating != 85 || *m.Reviews[1].Rating != 70 || *m.Reviews[0].Review.Text != "Great" || len(m.Reviews[0].Comments) != 1 {
		t.Fatalf("reviews = %+v", m.Reviews)
	}
	if m.Collections[0].Rank != 1 || m.Collections[0].CollectionName != "Completed" {
		t.Fatalf("collections = %+v", m.Collections)
	}
	for _, bad := range []string{`{"progress": "NaN"}`, `{"progress": "abc"}`} {
		var s Seen
		if json.Unmarshal([]byte(bad), &s) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	// written back, it reads the same
	b, _ := json.Marshal(ex)
	var again CompleteExport
	if err := json.Unmarshal(b, &again); err != nil || *again.Metadata[0].Reviews[0].Rating != 85 {
		t.Fatalf("round trip: %v", err)
	}
	if h := again.Metadata[0].SeenHistory; h[0].State != "completed" || *h[1].ManualTimeSpent != 90 || !strings.Contains(string(b), `"manual_time_spent":"5400"`) {
		t.Fatalf("round trip: %+v", h)
	}
	// what ikki wrote before 0.1.31 has minutes
	var old Seen
	if err := json.Unmarshal([]byte(`{"progress": 100, "manual_time_spent": 90}`), &old); err != nil || *old.ManualTimeSpent != 90 {
		t.Fatalf("minutes: %+v, %v", old, err)
	}
}
