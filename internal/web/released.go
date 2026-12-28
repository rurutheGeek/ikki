package web

import (
	"context"
	"errors"
	"time"

	"github.com/rurutheGeek/ikki/internal/i18n"
	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

// How much of an anime, a manga or a show is out.

// statusOf names the state of a work; what goes on has a word of its own for
// anime and manga.
func statusOf(lang string, m *store.Metadata) string {
	if m.ProductionStatus == "" {
		return ""
	}
	if media.Status(m.ProductionStatus) == media.StatusOngoing && (m.Lot == media.Anime || m.Lot == media.Manga) {
		return i18n.T(lang, "status.ongoing."+string(m.Lot))
	}
	return i18n.Status(lang, m.ProductionStatus)
}

// releasedParts lists the volumes, chapters and episodes of a work, volumes first.
func releasedParts(lang string, m *store.Metadata, now time.Time) (out []string) {
	sp := &m.Specifics
	goesOn := media.Unfinished(m.ProductionStatus)
	st := media.Status(m.ProductionStatus)
	add := func(unit string, n any) {
		key := "item." + unit // the state is not known, or nothing is out
		if st == media.StatusFinished || st == media.StatusCancelled {
			key = "released." + unit
		}
		out = append(out, i18n.T(lang, key, n))
	}
	switch m.Lot {
	case media.Manga, media.ComicBook:
		if sp.Volumes > 0 && goesOn {
			out = append(out, i18n.T(lang, "released.volumes_so_far", sp.Volumes))
		} else if sp.Volumes > 0 {
			add("volumes", sp.Volumes)
		}
		// of a manga that goes on, only the translated chapters are known
		if sp.Chapters > 0 && !goesOn {
			add("chapters", sp.Chapters)
		}
	case media.Anime, media.Show:
		total := sp.Episodes
		if m.Lot == media.Show {
			total = sp.ShowEpisodes()
		}
		aired, known := sp.Aired(now)
		switch {
		case goesOn && known && aired == 0: // announced
		case goesOn && known && m.Lot == media.Anime && total > aired:
			out = append(out, i18n.T(lang, "released.episodes_of", aired, total))
		case goesOn && known:
			out = append(out, i18n.T(lang, "released.episodes_so_far", aired))
		case total > 0:
			add("episodes", total)
		}
	default: // a podcast made by hand
		if sp.Episodes > 0 {
			add("episodes", sp.Episodes)
		}
	}
	return out
}

// released is how much of a work is out and whether it is finished, in the
// few words that fit on a card.
func released(lang string, m *store.Metadata, now time.Time) string {
	switch m.Lot {
	case media.Manga, media.ComicBook, media.Anime, media.Show:
	default:
		return ""
	}
	parts, state := releasedParts(lang, m, now), statusOf(lang, m)
	st := media.Status(m.ProductionStatus)
	switch {
	case st == media.StatusUpcoming || st == media.StatusInProduction || len(parts) == 0:
		return state
	case st == media.StatusOngoing || state == "":
		return parts[0]
	}
	return i18n.T(lang, "released.with_state", parts[0], state)
}

// volumesTimeout bounds what a page waits for the count of volumes.
const volumesTimeout = 5 * time.Second

// fillVolumes asks MangaUpdates for the volumes when the source of a manga
// does not count them, as most do while it goes on. old is the stored work.
func (s *Server) fillVolumes(ctx context.Context, old *store.Metadata, d *media.Details) error {
	id := string(media.MangaUpdates)
	if d.Lot != media.Manga || d.Source == media.MangaUpdates || d.Specifics.Volumes > 0 || media.Status(d.ProductionStatus) == media.StatusUpcoming {
		return nil
	}
	p, _ := s.Registry.Get(media.MangaUpdates)
	src, ok := p.(media.VolumeSource)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, volumesTimeout)
	defer cancel()
	known, n, err := src.Volumes(ctx, *d, old.ExternalIDs[id])
	if errors.Is(err, media.ErrNotFound) {
		return nil
	}
	if err != nil { // the last count is better than none
		known, n = old.ExternalIDs[id], old.Specifics.Volumes
	}
	if known != "" {
		if d.ExternalIDs == nil {
			d.ExternalIDs = map[string]string{}
		}
		d.ExternalIDs[id] = known
		d.Specifics.Volumes = n
	}
	return err
}

// RefreshReleased fetches a work again to see how much of it is out.
func (s *Server) RefreshReleased(ctx context.Context, metadataID string) error {
	m, err := s.Store.Metadata(ctx, metadataID)
	if err != nil {
		return err
	}
	_, err = s.fetchDetails(ctx, m)
	return err
}
