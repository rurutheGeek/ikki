package integrations

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/rurutheGeek/ikki/internal/transfer"
)

// GenericJSONSink receives Ryot CompleteExport JSON and turns each seen history
// entry into a Progress update.
type GenericJSONSink struct{}

func NewGenericJSONSink() *GenericJSONSink { return &GenericJSONSink{} }

func (GenericJSONSink) Provider() string { return "generic_json_sink" }

func (GenericJSONSink) Fields() []Field { return nil }

func (GenericJSONSink) Parse(settings map[string]string, r *http.Request, body []byte) ([]Progress, error) {
	var exp transfer.CompleteExport
	if err := json.Unmarshal(body, &exp); err != nil {
		return nil, err
	}
	var out []Progress
	for _, item := range exp.Metadata {
		for _, seen := range item.SeenHistory {
			p := Progress{
				Lot:        item.Lot,
				Source:     item.Source,
				Identifier: item.Identifier,
				Title:      item.SourceID,
			}
			if seen.Progress != nil {
				p.Progress = *seen.Progress
			}
			if seen.ShowSeasonNumber != nil {
				p.Season = *seen.ShowSeasonNumber
			}
			if seen.ShowEpisodeNumber != nil {
				p.Episode = *seen.ShowEpisodeNumber
			} else if seen.AnimeEpisodeNumber != nil {
				p.Episode = *seen.AnimeEpisodeNumber
			}
			if seen.MangaChapterNumber != nil {
				p.Chapter = *seen.MangaChapterNumber
			}
			if seen.MangaVolumeNumber != nil {
				p.Volume = *seen.MangaVolumeNumber
			}
			if seen.PodcastEpisodeNumber != nil {
				p.PodcastEpisode = *seen.PodcastEpisodeNumber
			}
			if len(seen.ProvidersConsumedOn) > 0 {
				p.WatchedOn = strings.Join(seen.ProvidersConsumedOn, ", ")
			}
			out = append(out, p)
		}
	}
	return out, nil
}
