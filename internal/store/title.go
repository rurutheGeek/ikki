package store

import "context"

type titleLangKey struct{}

// WithTitleLang makes works loaded with ctx use the titles of that language.
func WithTitleLang(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, titleLangKey{}, lang)
}

func japanese(ctx context.Context) bool { return ctx.Value(titleLangKey{}) == "ja" }

// titleExpr is the SQL for the title a user sees, of the metadata table m.
func titleExpr(ctx context.Context) string {
	if japanese(ctx) {
		return "coalesce(m.title_ja, m.title)"
	}
	return "m.title"
}

// localize swaps in the Japanese title and keeps the source's own title next to it.
func (m *Metadata) localize(ctx context.Context) {
	m.SourceTitle = m.Title
	if japanese(ctx) && m.TitleJa != "" && m.TitleJa != m.Title {
		m.Title, m.OriginalTitle = m.TitleJa, m.Title
	}
}
