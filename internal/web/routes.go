package web

import "net/http"

func (s *Server) routes(mux *http.ServeMux) {
	s.apiRoutes(mux)
	// auth
	mux.HandleFunc("GET /auth/login", s.loginPage)
	mux.HandleFunc("POST /auth/login", s.loginPost)
	mux.HandleFunc("GET /auth/signup", s.signupPage)
	mux.HandleFunc("POST /auth/signup", s.signupPost)
	mux.HandleFunc("POST /auth/logout", s.logout)
	mux.HandleFunc("POST /auth/language", s.setLanguage)
	mux.HandleFunc("GET /auth/oidc", s.oidcStart)
	mux.HandleFunc("GET /auth/oidc/callback", s.oidcCallback)

	// dashboard and feeds
	mux.HandleFunc("GET /{$}", s.requireUser(s.dashboard))
	mux.HandleFunc("GET /activity", s.requireUser(s.activity))
	mux.HandleFunc("GET /user/{id}", s.requireUser(s.userPage))
	mux.HandleFunc("GET /search", s.requireUser(s.searchPage))
	mux.HandleFunc("GET /search/{lot}", s.requireUser(s.searchPart))
	mux.HandleFunc("GET /compare", s.requireUser(s.compare))
	mux.HandleFunc("GET /calendar", s.requireUser(s.calendarPage))
	mux.HandleFunc("GET /statistics", s.requireUser(s.statisticsPage))

	// media
	mux.HandleFunc("GET /media/{lot}", s.requireUser(s.mediaList))
	mux.HandleFunc("GET /media/{lot}/search", s.requireUser(s.mediaSearch))
	mux.HandleFunc("GET /media/{lot}/create", s.requireUser(s.customPage))
	mux.HandleFunc("POST /media/{lot}/create", s.requireUser(s.customPost))
	mux.HandleFunc("GET /open", s.requireUser(s.openItem))
	mux.HandleFunc("GET /open/quick", s.requireUser(s.newResultMenu))
	mux.HandleFunc("POST /open/quick", s.requireUser(s.newResultSave))
	mux.HandleFunc("GET /item/{id}", s.requireUser(s.itemPage))
	mux.HandleFunc("POST /item/{id}/refresh", s.requireUser(s.itemRefresh))
	mux.HandleFunc("POST /item/{id}/delete", s.requireUser(s.itemDelete))
	mux.HandleFunc("GET /item/{id}/quick", s.requireUser(s.quickMenu))
	mux.HandleFunc("POST /item/{id}/quick", s.requireUser(s.quickSave))
	mux.HandleFunc("POST /item/{id}/memo", s.requireUser(s.memoSave))
	mux.HandleFunc("POST /item/{id}/seen", s.requireUser(s.seenAdd))
	mux.HandleFunc("POST /seen/{id}", s.requireUser(s.seenUpdate))
	mux.HandleFunc("POST /seen/{id}/delete", s.requireUser(s.seenDelete))

	// reviews
	mux.HandleFunc("POST /review", s.requireUser(s.reviewSave))
	mux.HandleFunc("POST /review/{id}/delete", s.requireUser(s.reviewDelete))
	mux.HandleFunc("POST /review/{id}/comment", s.requireUser(s.commentAdd))
	mux.HandleFunc("POST /comment/{id}/delete", s.requireUser(s.commentDelete))
	mux.HandleFunc("POST /comment/{id}/like", s.requireUser(s.commentLike))

	// collections
	mux.HandleFunc("GET /collections", s.requireUser(s.collectionsPage))
	mux.HandleFunc("POST /collections", s.requireUser(s.collectionSave))
	mux.HandleFunc("GET /collections/{id}", s.requireUser(s.collectionPage))
	mux.HandleFunc("POST /collections/{id}/delete", s.requireUser(s.collectionDelete))
	mux.HandleFunc("POST /collections/{id}/add", s.requireUser(s.collectionAdd))
	mux.HandleFunc("POST /collections/{id}/remove", s.requireUser(s.collectionRemove))

	// genres, groups, people
	mux.HandleFunc("GET /genres", s.requireUser(s.genresPage))
	mux.HandleFunc("GET /genres/{id}", s.requireUser(s.genrePage))
	mux.HandleFunc("GET /group/{id}", s.requireUser(s.groupPage))
	mux.HandleFunc("GET /person/{id}", s.requireUser(s.personPage))

	// settings
	mux.HandleFunc("GET /settings", s.requireUser(s.settingsPage))
	mux.HandleFunc("POST /settings/preferences", s.requireUser(s.preferencesPost))
	mux.HandleFunc("POST /settings/profile", s.requireUser(s.profilePost))
	mux.HandleFunc("POST /settings/password", s.requireUser(s.passwordPost))
	mux.HandleFunc("GET /settings/imports", s.requireUser(s.importsPage))
	mux.HandleFunc("POST /settings/imports", s.requireUser(s.importStart))
	mux.HandleFunc("GET /settings/export", s.requireUser(s.exportDownload))
	mux.HandleFunc("GET /settings/sharing", s.requireUser(s.sharingPage))
	mux.HandleFunc("POST /settings/sharing", s.requireUser(s.sharingPost))
	mux.HandleFunc("GET /share/{token}", s.sharePage)
	mux.HandleFunc("GET /settings/integrations", s.requireUser(s.integrationsPage))
	mux.HandleFunc("POST /settings/integrations", s.requireUser(s.integrationsPost))
	mux.HandleFunc("POST /hooks/{id}", func(w http.ResponseWriter, r *http.Request) { s.Integrations.HandleWebhook(w, r) })
	mux.HandleFunc("GET /settings/notifications", s.requireUser(s.notificationsPage))
	mux.HandleFunc("POST /settings/notifications", s.requireUser(s.notificationsPost))
	mux.HandleFunc("POST /auth/passkey", s.passkeyLogin)
	mux.HandleFunc("POST /auth/passkey/finish", s.passkeyLoginFinish)
	mux.HandleFunc("POST /settings/security/passkeys", s.requireSession(s.passkeyAdd))
	mux.HandleFunc("POST /settings/security/passkeys/finish", s.requireSession(s.passkeyAddFinish))
	mux.HandleFunc("POST /settings/security/passkeys/delete", s.requireSession(s.passkeyDelete))
	mux.HandleFunc("GET /auth/code", s.codePage)
	mux.HandleFunc("POST /auth/code", s.codePost)
	mux.HandleFunc("GET /settings/security", s.requireSession(s.securityPage))
	mux.HandleFunc("POST /settings/security", s.requireSession(s.securityPost))
	mux.HandleFunc("GET /settings/sources", s.requireAdmin(s.sourcesPage))
	mux.HandleFunc("POST /settings/sources", s.requireAdmin(s.sourcesPost))
	mux.HandleFunc("GET /credits", s.requireUser(s.creditsPage))
	mux.HandleFunc("GET /settings/translation", s.requireAdmin(s.translationPage))
	mux.HandleFunc("POST /settings/translation", s.requireAdmin(s.translationPost))
	mux.HandleFunc("GET /settings/users", s.requireAdmin(s.usersPage))
	mux.HandleFunc("POST /settings/users", s.requireAdmin(s.userCreate))
	mux.HandleFunc("POST /settings/users/{id}", s.requireAdmin(s.userUpdate))
}
