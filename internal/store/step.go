package store

import (
	"math"

	"github.com/rurutheGeek/ikki/internal/media"
)

// Counter is what "one more" counts for a work, "" when it has nothing to count.
// Manga is counted in volumes until a chapter is recorded.
func Counter(lot media.Lot, e SeenExtra) string {
	switch lot {
	case media.Anime, media.Show:
		return "episode"
	case media.Podcast:
		return "podcast_episode"
	case media.Manga:
		if e.Chapter > 0 {
			return "chapter"
		}
		return "volume"
	}
	return ""
}

// Next is the position one further on. ok is false when the counter does not
// belong to the work.
func Next(m *Metadata, e SeenExtra, counter string) (_ SeenExtra, ok bool) {
	switch {
	case m.Lot == media.Anime && counter == "episode":
		e.Episode++
	case m.Lot == media.Podcast && counter == "podcast_episode":
		e.PodcastEpisode++
	case m.Lot == media.Manga && counter == "chapter":
		e.Chapter = math.Floor(e.Chapter) + 1
	case m.Lot == media.Manga && counter == "volume":
		e.Volume++
	case m.Lot == media.Show && counter == "episode":
		if e.Season == 0 && e.Episode == 0 {
			e.Season = 1
		}
		e.Episode++
		// after the last episode of a season comes the first of the next one
		var length, following int
		for _, x := range m.Specifics.Seasons {
			if x.Number == e.Season {
				length = len(x.Episodes)
			}
			if x.Number > e.Season && len(x.Episodes) > 0 && (following == 0 || x.Number < following) {
				following = x.Number
			}
		}
		if length > 0 && e.Episode > length && following > 0 {
			e.Season, e.Episode = following, 1
		}
	default:
		return e, false
	}
	return e, true
}

// AtEnd reports whether a position is the end of a work whose length is known.
// Podcasts go on, so they never end by themselves.
func AtEnd(m *Metadata, e SeenExtra) bool {
	sp := m.Specifics
	switch m.Lot {
	case media.Anime:
		return sp.Episodes > 0 && e.Episode >= sp.Episodes
	case media.Manga:
		if media.Unfinished(m.ProductionStatus) {
			return false
		}
		return sp.Chapters > 0 && e.Chapter >= sp.Chapters || sp.Volumes > 0 && e.Volume >= sp.Volumes
	case media.Show:
		return e.Season > 0 && ProgressFor(m, e) >= 100
	}
	return false
}
