package media

import (
	"context"
	"strings"
	"time"
)

// The states of a production, whatever the source calls them.
const (
	StatusFinished     = "finished"
	StatusOngoing      = "ongoing"
	StatusUpcoming     = "upcoming"
	StatusReleased     = "released"
	StatusInProduction = "in_production"
	StatusCancelled    = "cancelled"
	StatusHiatus       = "hiatus"
)

var statuses = map[string]string{
	"finished": StatusFinished, "finished airing": StatusFinished, "complete": StatusFinished, "completed": StatusFinished, "ended": StatusFinished,
	"releasing": StatusOngoing, "ongoing": StatusOngoing, "continuing": StatusOngoing, "returning series": StatusOngoing, "currently airing": StatusOngoing, "currently publishing": StatusOngoing,
	"not yet released": StatusUpcoming, "not yet aired": StatusUpcoming, "not yet published": StatusUpcoming, "unreleased": StatusUpcoming, "upcoming": StatusUpcoming,
	"released":      StatusReleased,
	"in production": StatusInProduction, "in development": StatusInProduction, "post production": StatusInProduction, "planned": StatusInProduction, "pilot": StatusInProduction, "rumored": StatusInProduction,
	"cancelled": StatusCancelled, "canceled": StatusCancelled, "discontinued": StatusCancelled,
	"hiatus": StatusHiatus, "on hiatus": StatusHiatus,
}

// StatusWords turns what a source calls the state of a production into words.
func StatusWords(s string) string { return strings.ReplaceAll(s, "_", " ") }

// Status is the state behind what a source calls it, "" when that is not known.
func Status(s string) string { return statuses[strings.ToLower(StatusWords(s))] }

// Continues reports whether more of a work can still come out, by what its
// source calls its state.
func Continues(s string) bool {
	switch Status(s) {
	case StatusOngoing, StatusHiatus, StatusUpcoming, StatusInProduction:
		return true
	}
	return false
}

// Unfinished reports whether a part of a work is out and more is to come.
func Unfinished(s string) bool { return Status(s) == StatusOngoing || Status(s) == StatusHiatus }

// Aired is how many episodes of an anime or a show were out at now. ok is
// false when the source does not tell.
func (sp *Specifics) Aired(now time.Time) (n int, ok bool) {
	next := 0
	for _, a := range sp.AiringSchedule {
		at, err := time.Parse(time.RFC3339, a.AiringAt)
		if err != nil {
			continue
		}
		ok = true
		if at.After(now) {
			if next == 0 || a.Episode < next {
				next = a.Episode
			}
		} else {
			n = max(n, a.Episode)
		}
	}
	if next > 0 {
		n = max(next-1, 0)
	}
	today := now.Format("2006-01-02")
	for _, se := range sp.Seasons {
		if se.Number == 0 {
			continue // specials
		}
		for _, ep := range se.Episodes {
			if ep.PublishDate != "" {
				ok = true
				if ep.PublishDate <= today {
					n++
				}
			}
		}
	}
	return n, ok
}

// ShowEpisodes counts the episodes of a show without the specials.
func (sp *Specifics) ShowEpisodes() (n int) {
	for _, se := range sp.Seasons {
		if se.Number > 0 {
			n += len(se.Episodes)
		}
	}
	return n
}

// VolumeSource is a provider that knows how many volumes of a manga of another
// source are out. known is the identifier an earlier call returned, or "". It
// answers ErrNotFound unless it is sure that it has the same work.
type VolumeSource interface {
	Volumes(ctx context.Context, d Details, known string) (identifier string, volumes int, err error)
}
