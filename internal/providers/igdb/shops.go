package igdb

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Stores whose numbers IGDB knows, by its external_game_sources.
var shops = map[string]int{"steam": 1, "gog": 5, "epic": 26}

const (
	shopBatch  = 100
	titleBatch = 20
)

// variable for tests; IGDB allows four requests a second
var shopPause = 300 * time.Millisecond

// FindByStore looks up games by their numbers in a store and answers the
// identifiers on IGDB, the likeliest first. An edition of a game stands for the
// game, as in the search.
func (p *Provider) FindByStore(ctx context.Context, shop string, numbers []string) (map[string][]string, error) {
	out := map[string][]string{}
	source, ok := shops[shop]
	if !ok {
		return out, nil
	}
	for i, batch := range slices.Collect(slices.Chunk(numbers, shopBatch)) {
		if i > 0 && !pause(ctx) {
			return nil, ctx.Err()
		}
		quoted := make([]string, len(batch))
		for i, x := range batch {
			quoted[i] = `"` + quote(x) + `"`
		}
		var rows []struct {
			UID  string `json:"uid"`
			Game *struct {
				ID            int  `json:"id"`
				VersionParent *int `json:"version_parent"`
			} `json:"game"`
		}
		body := fmt.Sprintf("fields uid,game.id,game.version_parent;\nwhere external_game_source = %d & uid = (%s) & game != null;\nsort id asc;\nlimit 500;",
			source, strings.Join(quoted, ","))
		if err := p.post(ctx, "external_games", body, &rows); err != nil {
			return nil, err
		}
		editions := map[string][]string{}
		for _, r := range rows {
			switch {
			case r.Game == nil || r.Game.ID == 0:
			case r.Game.VersionParent != nil:
				editions[r.UID] = append(editions[r.UID], strconv.Itoa(*r.Game.VersionParent))
			default:
				out[r.UID] = append(out[r.UID], strconv.Itoa(r.Game.ID))
			}
		}
		for uid, ids := range editions {
			out[uid] = append(out[uid], ids...)
		}
	}
	return out, nil
}

func pause(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(shopPause):
		return true
	}
}

type titled struct {
	Name string `json:"name"`
	Game *struct {
		ID            int  `json:"id"`
		VersionParent *int `json:"version_parent"`
	} `json:"game"`
	ID            int  `json:"id"`
	VersionParent *int `json:"version_parent"`
}

// FindByTitle looks up games by the exact name a store gives them, else by
// their name on IGDB among the games for computers. A title that several games
// have is left out.
func (p *Provider) FindByTitle(ctx context.Context, shop string, titles []string) (map[string]string, error) {
	out := map[string]string{}
	first := true
	look := func(endpoint, body string, titles []string) error {
		for batch := range slices.Chunk(titles, titleBatch) {
			if !first && !pause(ctx) {
				return ctx.Err()
			}
			first = false
			var names []string
			for _, t := range batch {
				for _, n := range []string{strings.TrimSpace(t), plain(t)} {
					if q := `name ~ "` + quote(n) + `"`; n != "" && !slices.Contains(names, q) {
						names = append(names, q)
					}
				}
			}
			if len(names) == 0 {
				continue
			}
			var rows []titled
			if err := p.post(ctx, endpoint, fmt.Sprintf(body, strings.Join(names, " | ")), &rows); err != nil {
				return err
			}
			games := map[string]map[int]bool{}
			for _, r := range rows {
				id, parent := r.ID, r.VersionParent
				if endpoint == "external_games" {
					if r.Game == nil {
						continue
					}
					id, parent = r.Game.ID, r.Game.VersionParent
				}
				if parent != nil {
					id = *parent
				}
				key := strings.ToLower(plain(r.Name))
				if games[key] == nil {
					games[key] = map[int]bool{}
				}
				games[key][id] = true
			}
			for _, t := range batch {
				if g := games[strings.ToLower(plain(t))]; len(g) == 1 {
					for id := range g {
						out[t] = strconv.Itoa(id)
					}
				}
			}
		}
		return nil
	}
	if source, ok := shops[shop]; ok {
		body := fmt.Sprintf("fields name,game.id,game.version_parent;\nwhere external_game_source = %d & game != null & (%%s);\nlimit 500;", source)
		if err := look("external_games", body, titles); err != nil {
			return nil, err
		}
	}
	rest := slices.DeleteFunc(slices.Clone(titles), func(t string) bool { return out[t] != "" })
	// 6, 14 and 3 are Windows, Mac and Linux
	if err := look("games", "fields name,version_parent;\nwhere platforms = (6,14,3) & (%s);\nlimit 500;", rest); err != nil {
		return nil, err
	}
	return out, nil
}

// plain is a title without the signs that only some write.
func plain(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("™", "", "®", "", "©", "", "’", "'").Replace(s)), " ")
}
