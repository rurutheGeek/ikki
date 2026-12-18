package musicbrainz

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// luceneEscape escapes MusicBrainz search syntax inside a quoted phrase.
func luceneEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// FindRecording returns the id of the recording with exactly this title by
// this artist, or "" when MusicBrainz has no clear match. durationSec (0 if
// unknown) breaks ties between versions.
func (p *Provider) FindRecording(ctx context.Context, title, artist string, durationSec int) (string, error) {
	title, artist = strings.TrimSpace(title), strings.TrimSpace(artist)
	if title == "" || artist == "" {
		return "", nil
	}
	q := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, luceneEscape(title), luceneEscape(artist))
	params := url.Values{"query": {q}, "fmt": {"json"}, "limit": {"10"}}
	var resp recordingSearchResponse
	if err := p.get(ctx, apiURL+"/recording?"+params.Encode(), &resp); err != nil {
		return "", err
	}
	best, bestDiff := "", int64(-1)
	for _, r := range resp.Recordings {
		if !strings.EqualFold(r.Title, title) || !creditedTo(r, artist) {
			continue
		}
		diff := int64(0)
		if durationSec > 0 && r.Length > 0 {
			diff = r.Length/1000 - int64(durationSec)
			if diff < 0 {
				diff = -diff
			}
			if diff > 15 {
				continue // another version
			}
		}
		if best == "" || diff < bestDiff {
			best, bestDiff = r.ID, diff
		}
	}
	return best, nil
}

func creditedTo(r recording, artist string) bool {
	var names []string
	for _, c := range r.ArtistCredit {
		names = append(names, c.Name, c.Artist.Name)
	}
	for _, n := range names {
		if strings.EqualFold(n, artist) {
			return true
		}
	}
	// "A & B" in the player, one credit per artist in MusicBrainz
	for _, part := range strings.FieldsFunc(artist, func(r rune) bool { return r == '&' || r == ',' || r == ';' || r == '/' }) {
		for _, n := range names {
			if strings.EqualFold(strings.TrimSpace(part), n) {
				return true
			}
		}
	}
	return false
}
