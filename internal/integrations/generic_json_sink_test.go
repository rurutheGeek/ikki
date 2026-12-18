package integrations

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rurutheGeek/ikki/internal/media"
)

// The generic JSON hook imports everything in the document, like Ryot.
func TestGenericJSONImportsAll(t *testing.T) {
	s, it, ctx := newService(t)
	s.Register(NewGenericJSONSink())
	it.Provider, it.Lot = "generic_json_sink", "sink"
	if _, err := s.Store.DB.ExecContext(ctx, `INSERT INTO integration(id, user_id, lot, provider, settings) VALUES (?,?,?,?, '{}')`,
		it.ID, it.UserID, it.Lot, it.Provider); err != nil {
		t.Fatal(err)
	}
	body := `{"metadata":[{"lot":"anime","source_id":"Frieren","identifier":"154587","source":"anilist",
	  "seen_history":[{"state":"completed","ended_on":"2024-03-22T00:00:00Z"}],
	  "reviews":[{"rating":"90","review":{"text":"great","visibility":"public"}}],
	  "collections":[{"collection_name":"Favorites","rank":"1","collection_id":"x","creator_user_id":"x","created_on":"2024-01-01T00:00:00Z","last_updated_on":"2024-01-01T00:00:00Z"}]}]}`
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hooks/{id}", s.HandleWebhook)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/hooks/"+it.ID, bytes.NewBufferString(body)))
	if rec.Code != 200 {
		t.Fatalf("hook = %d %s", rec.Code, rec.Body)
	}
	h := history(t, s, it, media.Anime, media.AniList, "154587")
	if len(h) != 1 || h[0].State != media.Completed || h[0].Progress != 100 {
		t.Fatalf("history = %+v", h)
	}
	var reviews, inFav int
	s.Store.DB.QueryRow(`SELECT count(*) FROM review WHERE user_id = ? AND rating = 90 AND text = 'great'`, it.UserID).Scan(&reviews)
	s.Store.DB.QueryRow(`SELECT count(*) FROM collection_entity e JOIN collection c ON c.id = e.collection_id WHERE c.user_id = ? AND c.name = 'Favorites'`, it.UserID).Scan(&inFav)
	if reviews != 1 || inFav != 1 {
		t.Fatalf("reviews %d, in Favorites %d", reviews, inFav)
	}
	// broken JSON is reported, not a crash
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/hooks/"+it.ID, bytes.NewBufferString(`{"metadata":`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("broken body = %d", rec.Code)
	}
}
