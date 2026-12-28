package mangaupdates

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// How many titles are searched and how many results are looked at closely.
const (
	maxTitles     = 3
	maxCandidates = 3
)

var _ media.VolumeSource = (*Provider)(nil)

// Volumes tells how many volumes of a manga of another source are out.
func (p *Provider) Volumes(ctx context.Context, d media.Details, known string) (string, int, error) {
	if known != "" {
		r, err := p.series(ctx, known)
		if err != nil {
			return "", 0, err
		}
		n, _, _ := extractStatus(r.Status)
		return known, n, nil
	}
	titles := titlesOf(d)
	seen := map[int64]bool{}
	var likely []metadataRecord // the same title and year, but not a known author
	for _, t := range titles[:min(len(titles), maxTitles)] {
		var resp searchResponse[searchResult]
		if err := common.Do(ctx, "POST", endpoint+"/series/search", nil, map[string]any{"search": t, "perpage": 10}, &resp); err != nil {
			return "", 0, err
		}
		for _, x := range resp.Results {
			if seen[x.Record.SeriesID] || len(seen) == maxCandidates || !sameKind(d.Novel, x.Record.Type) ||
				!sameTitle(titles, x.HitTitle, x.Record.Title) {
				continue
			}
			seen[x.Record.SeriesID] = true
			r, err := p.series(ctx, strconv.FormatInt(x.Record.SeriesID, 10))
			if err != nil {
				return "", 0, err
			}
			if sameAuthor(d, r.Authors) {
				return found(r)
			}
			likely = append(likely, r)
		}
	}
	// a name can be written in too many ways to rule a work out by it alone
	if len(likely) == 1 && d.PublishYear > 0 && parseYear(likely[0].Year) == d.PublishYear {
		return found(likely[0])
	}
	return "", 0, media.ErrNotFound
}

func found(r metadataRecord) (string, int, error) {
	n, _, _ := extractStatus(r.Status)
	return strconv.FormatInt(r.SeriesID, 10), n, nil
}

func (p *Provider) series(ctx context.Context, id string) (r metadataRecord, err error) {
	err = common.GetJSON(ctx, endpoint+"/series/"+url.PathEscape(id), nil, &r)
	return r, err
}

func sameKind(novel bool, typ string) bool {
	if novel {
		return typ == "Novel"
	}
	return typ != "Novel" && typ != "Artbook" && typ != "Doujinshi"
}

// titlesOf lists the titles of a work, the original one first.
func titlesOf(d media.Details) (out []string) {
	for _, t := range []string{d.TitleJa, d.OriginalTitle, d.Title} {
		if plain(t) != "" && !sameTitle(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func sameTitle(titles []string, others ...string) bool {
	return slices.ContainsFunc(titles, func(a string) bool {
		return slices.ContainsFunc(others, func(b string) bool {
			for _, note := range []string{"(Novel)", "（小説）"} {
				b = strings.TrimSuffix(strings.TrimSpace(b), note)
			}
			return plain(a) == plain(b)
		})
	})
}

// plain keeps the letters and digits of a title, so that spaces, marks and the
// width of characters do not matter.
func plain(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func sameAuthor(d media.Details, authors []itemAuthor) bool {
	var names []string
	for _, x := range d.People {
		names = append(names, nameKey(x.Name))
	}
	for _, x := range d.FreeCreators {
		names = append(names, nameKey(x.Name))
	}
	return slices.ContainsFunc(authors, func(a itemAuthor) bool {
		k := nameKey(a.Name)
		return k != "" && slices.Contains(names, k)
	})
}

var vowels = strings.NewReplacer("ā", "a", "ī", "i", "ū", "u", "ē", "e", "ō", "o", "ou", "o", "oo", "o", "oh", "o", "uu", "u")

// nameKey is the same for "Tatsuya Endou" and "ENDO Tatsuya".
func nameKey(s string) string {
	s, _, _ = strings.Cut(s, "(") // "Nagano (ナガノ)"
	parts := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i := range parts {
		parts[i] = vowels.Replace(parts[i])
	}
	slices.Sort(parts)
	return strings.Join(parts, " ")
}
