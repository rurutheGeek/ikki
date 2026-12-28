package web

import (
	"testing"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/store"
)

func TestReleased(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	air := func(first, n int, start time.Time) (out []media.AiringEpisode) {
		for i := range n {
			out = append(out, media.AiringEpisode{Episode: first + i, AiringAt: start.AddDate(0, 0, 7*i).Format(time.RFC3339)})
		}
		return out
	}
	eps := func(dates ...string) (out []media.Episode) {
		for i, d := range dates {
			out = append(out, media.Episode{Number: i + 1, PublishDate: d})
		}
		return out
	}
	soon, past := now.AddDate(0, 0, 3), now.AddDate(0, 0, -10)
	drama := []media.Season{{Number: 0, Episodes: eps("2025-01-01")}, {Number: 1, Episodes: eps("2025-04-01", "2025-04-08")},
		{Number: 2, Episodes: eps("2026-12-21", "2026-12-28", "2027-01-04", "")}}
	for _, c := range []struct {
		name, status string
		lot          media.Lot
		sp           media.Specifics
		card, en     string
		facts        int
	}{
		{"a manga that goes on", "releasing", media.Manga, media.Specifics{Volumes: 18, Chapters: 13}, "既刊18巻", "18 volumes so far", 1},
		{"its volumes are unknown", "releasing", media.Manga, media.Specifics{Chapters: 13}, "連載中", "Publishing", 0},
		{"finished", "finished", media.Manga, media.Specifics{Volumes: 33, Chapters: 324}, "全33巻 完結", "33 volumes, Finished", 2},
		{"finished, only chapters", "Complete", media.Manga, media.Specifics{Chapters: 24.5}, "全24.5話 完結", "24.5 chapters, Finished", 1},
		{"stopped", "cancelled", media.Manga, media.Specifics{Volumes: 3}, "全3巻 打ち切り", "3 volumes, Cancelled", 1},
		{"resting", "HIATUS", media.Manga, media.Specifics{Volumes: 21}, "既刊21巻 休止中", "21 volumes so far, On hiatus", 1},
		{"a custom one", "", media.Manga, media.Specifics{Volumes: 5}, "5 巻", "5 volumes", 1},
		{"nothing known", "", media.Manga, media.Specifics{}, "", "", 0},
		{"on air", "releasing", media.Anime, media.Specifics{Episodes: 25, AiringSchedule: air(13, 13, soon)}, "12話まで（全25話）", "12 of 25 episodes", 1},
		{"on air since the last look", "releasing", media.Anime, media.Specifics{Episodes: 25, AiringSchedule: air(13, 13, past)}, "14話まで（全25話）", "14 of 25 episodes", 1},
		{"without an end", "releasing", media.Anime, media.Specifics{AiringSchedule: air(1181, 3, soon)}, "1180話まで", "1180 episodes so far", 1},
		{"all episodes were on", "releasing", media.Anime, media.Specifics{Episodes: 12, AiringSchedule: air(11, 2, now.AddDate(0, 0, -20))}, "12話まで", "12 episodes so far", 1},
		{"starts soon", "not_yet_released", media.Anime, media.Specifics{Episodes: 12, AiringSchedule: air(1, 12, soon)}, "公開前", "Upcoming", 1},
		{"on air, nothing was on", "releasing", media.Anime, media.Specifics{Episodes: 12, AiringSchedule: air(1, 12, soon)}, "放送中", "Airing", 0},
		{"an anime that is over", "finished", media.Anime, media.Specifics{Episodes: 28}, "全28話 完結", "28 episodes, Finished", 1},
		{"a drama that goes on", "Returning Series", media.Show, media.Specifics{Seasons: drama}, "4話まで", "4 episodes so far", 1},
		{"a drama that is over", "Ended", media.Show, media.Specifics{Seasons: drama}, "全6話 完結", "6 episodes, Finished", 1},
		{"a comic made by hand", "", media.ComicBook, media.Specifics{Volumes: 4, Chapters: 30}, "4 巻", "4 volumes", 2},
		{"a podcast made by hand", "", media.Podcast, media.Specifics{Episodes: 40}, "", "", 1},
		{"a film", "Released", media.Movie, media.Specifics{Runtime: 120}, "", "", 0},
	} {
		m := &store.Metadata{Lot: c.lot, ProductionStatus: c.status, Specifics: c.sp}
		if got := released("ja", m, now); got != c.card {
			t.Errorf("%s: %q, want %q", c.name, got, c.card)
		}
		if got := released("en", m, now); got != c.en {
			t.Errorf("%s: %q, want %q", c.name, got, c.en)
		}
		if got := releasedParts("ja", m, now); len(got) != c.facts {
			t.Errorf("%s: facts %q", c.name, got)
		}
	}
}
