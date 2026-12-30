package i18n

import (
	"bufio"
	"bytes"
	"embed"
	"strings"
	"sync"
)

// Genre and tag names come from the sources in English. genres/<lang>.tsv
// maps them (as AniList, MangaUpdates and IGDB spell them) to a language;
// names not in the list are shown as they are.

//go:embed genres/*.tsv
var genreFiles embed.FS

var (
	genreOnce sync.Once
	genreMaps = map[string]map[string]string{}
)

func loadGenres() {
	for _, l := range Languages {
		b, err := genreFiles.ReadFile("genres/" + l.Code + ".tsv")
		if err != nil {
			continue
		}
		m := map[string]string{}
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			en, name, ok := strings.Cut(sc.Text(), "\t")
			if ok && en != "" && name != "" {
				m[strings.ToLower(en)] = name
			}
		}
		genreMaps[l.Code] = m
	}
}

// Genre returns a genre or tag name in lang.
func Genre(lang, name string) string {
	genreOnce.Do(loadGenres)
	if v, ok := genreMaps[lang][strings.ToLower(name)]; ok {
		return v
	}
	if v, ok := find(lang, GenreKey(name)); ok {
		return v
	}
	return name
}

// GenreKey is where a plugin puts the texts of a genre.
func GenreKey(name string) string { return "genre." + strings.ToLower(name) }

// GenreName is the English name of a genre of a plugin that somebody typed in
// any language; others stay as they are.
func GenreName(typed string) string {
	if m := added.Load(); m != nil {
		for key, texts := range *m {
			if strings.HasPrefix(key, "genre.") && texts["en"] != "" {
				for _, t := range texts {
					if strings.EqualFold(t, typed) {
						return texts["en"]
					}
				}
			}
		}
	}
	return typed
}
