// Package youtubemusic provides music tracks from YouTube Music (no key needed).
// It uses the public InnerTube JSON endpoints with the WEB_REMIX client context.
package youtubemusic

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

const (
	innerTubeURL = "https://music.youtube.com/youtubei/v1/"
	pageSize     = 20
	clientName   = "WEB_REMIX"
	clientVer    = "1.20241125.01.00"
	// Base64 search filter for songs (same value used by YouTube Music web).
	songsFilter = "EgWKAQIIAWoKEAkQBRAKEAMQBA%3D%3D"
	userAgent   = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) Source() media.Source { return media.YoutubeMusic }
func (p *Provider) Lots() []media.Lot    { return []media.Lot{media.Music} }

func (p *Provider) post(ctx context.Context, endpoint string, body map[string]any, out any) error {
	body["context"] = map[string]any{
		"client": map[string]any{
			"clientName":    clientName,
			"clientVersion": clientVer,
			"hl":            "en",
			"gl":            "US",
		},
	}
	headers := map[string]string{
		"User-Agent": userAgent,
		"Origin":     "https://music.youtube.com",
		"Referer":    "https://music.youtube.com/",
	}
	return common.Do(ctx, "POST", innerTubeURL+endpoint+"?prettyPrint=false", headers, body, out)
}

type navigationEndpoint struct {
	WatchEndpoint *struct {
		VideoID string `json:"videoId"`
	} `json:"watchEndpoint"`
	BrowseEndpoint *struct {
		BrowseID string `json:"browseId"`
		Configs  struct {
			MusicConfig struct {
				PageType string `json:"pageType"`
			} `json:"browseEndpointContextMusicConfig"`
		} `json:"browseEndpointContextSupportedConfigs"`
	} `json:"browseEndpoint"`
}

type textRun struct {
	Text               string              `json:"text"`
	NavigationEndpoint *navigationEndpoint `json:"navigationEndpoint"`
}

type runText struct {
	Runs []textRun `json:"runs"`
}

func (t runText) String() string {
	var b strings.Builder
	for _, r := range t.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

type thumbnail struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func imageURLs(thumbs []thumbnail) []string {
	sorted := append([]thumbnail(nil), thumbs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Width*sorted[i].Height > sorted[j].Width*sorted[j].Height
	})
	var out []string
	seen := map[string]bool{}
	for _, t := range sorted {
		if t.URL == "" || seen[t.URL] {
			continue
		}
		seen[t.URL] = true
		out = append(out, t.URL)
	}
	return out
}

func firstImage(thumbs []thumbnail) string {
	if urls := imageURLs(thumbs); len(urls) > 0 {
		return urls[0]
	}
	return ""
}

type musicThumbnail struct {
	MusicThumbnailRenderer struct {
		Thumbnail struct {
			Thumbnails []thumbnail `json:"thumbnails"`
		} `json:"thumbnail"`
	} `json:"musicThumbnailRenderer"`
}

func (m *musicThumbnail) thumbs() []thumbnail {
	if m == nil {
		return nil
	}
	return m.MusicThumbnailRenderer.Thumbnail.Thumbnails
}

type flexColumn struct {
	MusicResponsiveListItemFlexColumnRenderer struct {
		Text runText `json:"text"`
	} `json:"musicResponsiveListItemFlexColumnRenderer"`
}

type responsiveListItem struct {
	VideoID          string `json:"videoId"`
	PlaylistItemData struct {
		VideoID string `json:"videoId"`
	} `json:"playlistItemData"`
	NavigationEndpoint *navigationEndpoint `json:"navigationEndpoint"`
	FlexColumns        []flexColumn        `json:"flexColumns"`
	Thumbnail          *musicThumbnail     `json:"thumbnail"`
}

func (r *responsiveListItem) title() string {
	if len(r.FlexColumns) > 0 {
		return strings.TrimSpace(r.FlexColumns[0].MusicResponsiveListItemFlexColumnRenderer.Text.String())
	}
	return ""
}

func (r *responsiveListItem) videoID() string {
	if r.PlaylistItemData.VideoID != "" {
		return r.PlaylistItemData.VideoID
	}
	if r.VideoID != "" {
		return r.VideoID
	}
	if r.NavigationEndpoint != nil && r.NavigationEndpoint.WatchEndpoint != nil && r.NavigationEndpoint.WatchEndpoint.VideoID != "" {
		return r.NavigationEndpoint.WatchEndpoint.VideoID
	}
	for _, col := range r.FlexColumns {
		for _, run := range col.MusicResponsiveListItemFlexColumnRenderer.Text.Runs {
			if run.NavigationEndpoint != nil && run.NavigationEndpoint.WatchEndpoint != nil && run.NavigationEndpoint.WatchEndpoint.VideoID != "" {
				return run.NavigationEndpoint.WatchEndpoint.VideoID
			}
		}
	}
	return ""
}

type continuationData struct {
	NextContinuationData *struct {
		Continuation string `json:"continuation"`
	} `json:"nextContinuationData"`
}

func firstContinuation(list []continuationData) string {
	for _, c := range list {
		if c.NextContinuationData != nil && c.NextContinuationData.Continuation != "" {
			return c.NextContinuationData.Continuation
		}
	}
	return ""
}

type shelfItem struct {
	MusicResponsiveListItemRenderer *responsiveListItem `json:"musicResponsiveListItemRenderer"`
}

type musicShelf struct {
	Contents      []shelfItem        `json:"contents"`
	Continuations []continuationData `json:"continuations"`
}

type searchResponse struct {
	Contents struct {
		TabbedSearchResultsRenderer struct {
			Tabs []struct {
				TabRenderer struct {
					Content struct {
						SectionListRenderer struct {
							Contents []struct {
								MusicShelfRenderer *musicShelf `json:"musicShelfRenderer"`
							} `json:"contents"`
						} `json:"sectionListRenderer"`
					} `json:"content"`
				} `json:"tabRenderer"`
			} `json:"tabs"`
		} `json:"tabbedSearchResultsRenderer"`
	} `json:"contents"`
	ContinuationContents struct {
		MusicShelfContinuation *musicShelf `json:"musicShelfContinuation"`
	} `json:"continuationContents"`
}

func (r *searchResponse) shelf() (*musicShelf, string) {
	if r.ContinuationContents.MusicShelfContinuation != nil {
		s := r.ContinuationContents.MusicShelfContinuation
		return s, firstContinuation(s.Continuations)
	}
	for _, tab := range r.Contents.TabbedSearchResultsRenderer.Tabs {
		for _, sec := range tab.TabRenderer.Content.SectionListRenderer.Contents {
			if sec.MusicShelfRenderer != nil {
				return sec.MusicShelfRenderer, firstContinuation(sec.MusicShelfRenderer.Continuations)
			}
		}
	}
	return nil, ""
}

func (p *Provider) Search(ctx context.Context, lot media.Lot, query string, page int) (media.SearchResults, error) {
	var out media.SearchResults
	if page < 1 {
		page = 1
	}
	var resp searchResponse
	if err := p.post(ctx, "search", map[string]any{"query": query, "params": songsFilter}, &resp); err != nil {
		return out, err
	}
	for pno := 1; pno < page; pno++ {
		_, cont := resp.shelf()
		if cont == "" {
			out.Total = (page - 1) * pageSize
			return out, nil
		}
		var next searchResponse
		if err := p.post(ctx, "search", map[string]any{"continuation": cont}, &next); err != nil {
			return out, err
		}
		resp = next
	}
	shelf, cont := resp.shelf()
	if shelf != nil {
		for _, entry := range shelf.Contents {
			r := entry.MusicResponsiveListItemRenderer
			if r == nil {
				continue
			}
			id := r.videoID()
			title := r.title()
			if id == "" || title == "" {
				continue
			}
			out.Items = append(out.Items, media.SearchItem{
				Lot:        lot,
				Source:     media.YoutubeMusic,
				Identifier: id,
				Title:      title,
				Image:      firstImage(r.Thumbnail.thumbs()),
			})
		}
	}
	out.Total = (page-1)*pageSize + len(out.Items)
	out.HasNext = cont != ""
	return out, nil
}

type playerResponse struct {
	PlayabilityStatus struct {
		Status string `json:"status"`
	} `json:"playabilityStatus"`
	VideoDetails struct {
		VideoID       string `json:"videoId"`
		Title         string `json:"title"`
		LengthSeconds string `json:"lengthSeconds"`
		ChannelID     string `json:"channelId"`
		Author        string `json:"author"`
		ViewCount     string `json:"viewCount"`
		Thumbnail     struct {
			Thumbnails []thumbnail `json:"thumbnails"`
		} `json:"thumbnail"`
	} `json:"videoDetails"`
	Microformat struct {
		MicroformatDataRenderer struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Thumbnail   struct {
				Thumbnails []thumbnail `json:"thumbnails"`
			} `json:"thumbnail"`
		} `json:"microformatDataRenderer"`
	} `json:"microformat"`
}

type playlistPanelVideo struct {
	VideoID        string  `json:"videoId"`
	Title          runText `json:"title"`
	LongBylineText runText `json:"longBylineText"`
	Selected       bool    `json:"selected"`
	Thumbnail      struct {
		Thumbnails []thumbnail `json:"thumbnails"`
	} `json:"thumbnail"`
}

type nextResponse struct {
	Contents struct {
		SingleColumnMusicWatchNextResultsRenderer struct {
			TabbedRenderer struct {
				WatchNextTabbedResultsRenderer struct {
					Tabs []struct {
						TabRenderer struct {
							Content struct {
								MusicQueueRenderer struct {
									Content struct {
										PlaylistPanelRenderer struct {
											Contents []struct {
												PlaylistPanelVideoRenderer *playlistPanelVideo `json:"playlistPanelVideoRenderer"`
											} `json:"contents"`
										} `json:"playlistPanelRenderer"`
									} `json:"content"`
								} `json:"musicQueueRenderer"`
							} `json:"content"`
						} `json:"tabRenderer"`
					} `json:"tabs"`
				} `json:"watchNextTabbedResultsRenderer"`
			} `json:"tabbedRenderer"`
		} `json:"singleColumnMusicWatchNextResultsRenderer"`
	} `json:"contents"`
}

func (r *nextResponse) queue() []*playlistPanelVideo {
	var out []*playlistPanelVideo
	tabs := r.Contents.SingleColumnMusicWatchNextResultsRenderer.TabbedRenderer.WatchNextTabbedResultsRenderer.Tabs
	for _, tab := range tabs {
		items := tab.TabRenderer.Content.MusicQueueRenderer.Content.PlaylistPanelRenderer.Contents
		for _, it := range items {
			if it.PlaylistPanelVideoRenderer != nil && it.PlaylistPanelVideoRenderer.VideoID != "" {
				out = append(out, it.PlaylistPanelVideoRenderer)
			}
		}
	}
	return out
}

type artistRef struct {
	ID   string
	Name string
}

type bylineInfo struct {
	Artists   []artistRef
	AlbumID   string
	AlbumName string
	Year      int
}

var yearRe = regexp.MustCompile(`\b(19|20)\d{2}\b`)

func parseByline(rt runText) bylineInfo {
	var info bylineInfo
	for _, run := range rt.Runs {
		if run.NavigationEndpoint != nil && run.NavigationEndpoint.BrowseEndpoint != nil {
			be := run.NavigationEndpoint.BrowseEndpoint
			switch be.Configs.MusicConfig.PageType {
			case "MUSIC_PAGE_TYPE_ARTIST":
				if name := strings.TrimSpace(run.Text); name != "" && be.BrowseID != "" {
					info.Artists = append(info.Artists, artistRef{ID: be.BrowseID, Name: name})
				}
			case "MUSIC_PAGE_TYPE_ALBUM":
				info.AlbumID = be.BrowseID
				info.AlbumName = strings.TrimSpace(run.Text)
			}
		}
	}
	// The year is usually the final plain run after the album name.
	seenAlbum := false
	for _, run := range rt.Runs {
		text := strings.TrimSpace(run.Text)
		if run.NavigationEndpoint != nil && run.NavigationEndpoint.BrowseEndpoint != nil {
			if run.NavigationEndpoint.BrowseEndpoint.Configs.MusicConfig.PageType == "MUSIC_PAGE_TYPE_ALBUM" {
				seenAlbum = true
			}
			continue
		}
		if seenAlbum {
			if m := yearRe.FindString(text); m != "" {
				if y, err := strconv.Atoi(m); err == nil {
					info.Year = y
					break
				}
			}
		}
	}
	return info
}

func parseSeconds(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func (p *Provider) Details(ctx context.Context, lot media.Lot, identifier string) (media.Details, error) {
	var d media.Details
	id := strings.TrimSpace(identifier)
	if id == "" {
		return d, media.ErrNotFound
	}
	var player playerResponse
	if err := p.post(ctx, "player", map[string]any{"videoId": id}, &player); err != nil {
		return d, err
	}
	vd := player.VideoDetails
	if vd.VideoID == "" {
		return d, media.ErrNotFound
	}
	var next nextResponse
	if err := p.post(ctx, "next", map[string]any{"videoId": id, "playlistId": "RDAMVM" + id}, &next); err != nil {
		return d, err
	}
	queue := next.queue()
	var current *playlistPanelVideo
	for _, item := range queue {
		if item.VideoID == id {
			current = item
			break
		}
	}
	if current == nil {
		for _, item := range queue {
			if item.Selected {
				current = item
				break
			}
		}
	}
	if current == nil && len(queue) > 0 {
		current = queue[0]
	}
	info := bylineInfo{}
	if current != nil {
		info = parseByline(current.LongBylineText)
	}
	if len(info.Artists) == 0 && vd.Author != "" {
		info.Artists = append(info.Artists, artistRef{ID: vd.ChannelID, Name: vd.Author})
	}
	var thumbs []thumbnail
	thumbs = append(thumbs, vd.Thumbnail.Thumbnails...)
	thumbs = append(thumbs, player.Microformat.MicroformatDataRenderer.Thumbnail.Thumbnails...)
	if current != nil {
		thumbs = append(thumbs, current.Thumbnail.Thumbnails...)
	}
	d = media.Details{
		Lot:         lot,
		Source:      media.YoutubeMusic,
		Identifier:  id,
		Title:       vd.Title,
		PublishYear: info.Year,
		SourceURL:   "https://music.youtube.com/watch?v=" + url.QueryEscape(id),
		Images:      imageURLs(thumbs),
		Specifics:   media.Specifics{Album: info.AlbumName},
	}
	if vd.Title == "" {
		d.Title = player.Microformat.MicroformatDataRenderer.Title
	}
	for _, artist := range info.Artists {
		if artist.Name == "" {
			continue
		}
		if artist.ID != "" {
			d.People = append(d.People, media.PersonRef{
				Source:     media.YoutubeMusic,
				Identifier: artist.ID,
				Name:       artist.Name,
				Role:       "Artist",
			})
		} else {
			d.FreeCreators = append(d.FreeCreators, media.FreeCreator{Name: artist.Name, Role: "Artist"})
		}
	}
	d.Specifics.ByVariousArtists = len(info.Artists) > 1
	if secs := parseSeconds(vd.LengthSeconds); secs > 0 {
		d.Specifics.Runtime = (secs + 30) / 60
	}
	if info.AlbumID != "" {
		title := info.AlbumName
		if title == "" {
			title = info.AlbumID
		}
		d.Groups = append(d.Groups, media.GroupRef{
			Source:     media.YoutubeMusic,
			Identifier: info.AlbumID,
			Title:      title,
		})
	}
	seen := map[string]bool{id: true}
	for _, item := range queue {
		if item.VideoID == "" || seen[item.VideoID] {
			continue
		}
		title := strings.TrimSpace(item.Title.String())
		if title == "" {
			continue
		}
		seen[item.VideoID] = true
		itemInfo := parseByline(item.LongBylineText)
		d.Suggestions = append(d.Suggestions, media.SearchItem{
			Lot:         media.Music,
			Source:      media.YoutubeMusic,
			Identifier:  item.VideoID,
			Title:       title,
			Image:       firstImage(item.Thumbnail.Thumbnails),
			PublishYear: itemInfo.Year,
		})
	}
	return d, nil
}

type albumHeader struct {
	Title            runText `json:"title"`
	Subtitle         runText `json:"subtitle"`
	StraplineTextOne runText `json:"straplineTextOne"`
	SecondSubtitle   runText `json:"secondSubtitle"`
	Description      *struct {
		MusicDescriptionShelfRenderer struct {
			Description runText `json:"description"`
		} `json:"musicDescriptionShelfRenderer"`
	} `json:"description"`
	Thumbnail musicThumbnail `json:"thumbnail"`
	Buttons   []struct {
		MusicPlayButtonRenderer *struct {
			PlayNavigationEndpoint struct {
				WatchPlaylistEndpoint struct {
					PlaylistID string `json:"playlistId"`
				} `json:"watchPlaylistEndpoint"`
			} `json:"playNavigationEndpoint"`
		} `json:"musicPlayButtonRenderer"`
	} `json:"buttons"`
}

type albumBrowseResponse struct {
	Contents struct {
		TwoColumnBrowseResultsRenderer struct {
			Tabs []struct {
				TabRenderer struct {
					Content struct {
						SectionListRenderer struct {
							Contents []struct {
								MusicResponsiveHeaderRenderer *albumHeader `json:"musicResponsiveHeaderRenderer"`
							} `json:"contents"`
						} `json:"sectionListRenderer"`
					} `json:"content"`
				} `json:"tabRenderer"`
			} `json:"tabs"`
			SecondaryContents struct {
				SectionListRenderer struct {
					Contents []struct {
						MusicShelfRenderer *musicShelf `json:"musicShelfRenderer"`
					} `json:"contents"`
				} `json:"sectionListRenderer"`
			} `json:"secondaryContents"`
		} `json:"twoColumnBrowseResultsRenderer"`
	} `json:"contents"`
	Microformat struct {
		MicroformatDataRenderer struct {
			Thumbnail struct {
				Thumbnails []thumbnail `json:"thumbnails"`
			} `json:"thumbnail"`
		} `json:"microformatDataRenderer"`
	} `json:"microformat"`
}

func (r *albumBrowseResponse) header() *albumHeader {
	tabs := r.Contents.TwoColumnBrowseResultsRenderer.Tabs
	for _, tab := range tabs {
		for _, sec := range tab.TabRenderer.Content.SectionListRenderer.Contents {
			if sec.MusicResponsiveHeaderRenderer != nil {
				return sec.MusicResponsiveHeaderRenderer
			}
		}
	}
	return nil
}

func parseYear(s string) int {
	if m := yearRe.FindString(s); m != "" {
		if y, err := strconv.Atoi(m); err == nil {
			return y
		}
	}
	return 0
}

func (p *Provider) GroupDetails(ctx context.Context, lot media.Lot, identifier string) (media.GroupDetails, error) {
	var out media.GroupDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	var resp albumBrowseResponse
	if err := p.post(ctx, "browse", map[string]any{"browseId": id}, &resp); err != nil {
		return out, err
	}
	header := resp.header()
	if header == nil {
		return out, media.ErrNotFound
	}
	title := strings.TrimSpace(header.Title.String())
	if title == "" {
		return out, media.ErrNotFound
	}
	year := parseYear(header.Subtitle.String())
	var thumbs []thumbnail
	thumbs = append(thumbs, header.Thumbnail.thumbs()...)
	thumbs = append(thumbs, resp.Microformat.MicroformatDataRenderer.Thumbnail.Thumbnails...)
	images := imageURLs(thumbs)
	out = media.GroupDetails{
		Lot:        media.Music,
		Source:     media.YoutubeMusic,
		Identifier: id,
		Title:      title,
		Images:     images,
		SourceURL:  "https://music.youtube.com/browse/" + url.PathEscape(id),
	}
	if header.Description != nil {
		out.Description = strings.TrimSpace(header.Description.MusicDescriptionShelfRenderer.Description.String())
	}
	for _, button := range header.Buttons {
		if button.MusicPlayButtonRenderer != nil {
			pid := button.MusicPlayButtonRenderer.PlayNavigationEndpoint.WatchPlaylistEndpoint.PlaylistID
			if pid != "" {
				out.SourceURL = "https://music.youtube.com/playlist?list=" + url.QueryEscape(pid)
				break
			}
		}
	}
	cover := ""
	if len(images) > 0 {
		cover = images[0]
	}
	for _, sec := range resp.Contents.TwoColumnBrowseResultsRenderer.SecondaryContents.SectionListRenderer.Contents {
		if sec.MusicShelfRenderer == nil {
			continue
		}
		for _, entry := range sec.MusicShelfRenderer.Contents {
			r := entry.MusicResponsiveListItemRenderer
			if r == nil {
				continue
			}
			trackID := r.videoID()
			trackTitle := r.title()
			if trackID == "" || trackTitle == "" {
				continue
			}
			img := firstImage(r.Thumbnail.thumbs())
			if img == "" {
				img = cover
			}
			out.Items = append(out.Items, media.SearchItem{
				Lot:         media.Music,
				Source:      media.YoutubeMusic,
				Identifier:  trackID,
				Title:       trackTitle,
				Image:       img,
				PublishYear: year,
			})
		}
	}
	return out, nil
}

type artistBrowseResponse struct {
	Header struct {
		MusicImmersiveHeaderRenderer *struct {
			Title       runText        `json:"title"`
			Description runText        `json:"description"`
			Thumbnail   musicThumbnail `json:"thumbnail"`
		} `json:"musicImmersiveHeaderRenderer"`
	} `json:"header"`
	Contents struct {
		SingleColumnBrowseResultsRenderer struct {
			Tabs []struct {
				TabRenderer struct {
					Content struct {
						SectionListRenderer struct {
							Contents []struct {
								MusicShelfRenderer *musicShelf `json:"musicShelfRenderer"`
							} `json:"contents"`
						} `json:"sectionListRenderer"`
					} `json:"content"`
				} `json:"tabRenderer"`
			} `json:"tabs"`
		} `json:"singleColumnBrowseResultsRenderer"`
	} `json:"contents"`
	Microformat struct {
		MicroformatDataRenderer struct {
			Thumbnail struct {
				Thumbnails []thumbnail `json:"thumbnails"`
			} `json:"thumbnail"`
		} `json:"microformatDataRenderer"`
	} `json:"microformat"`
}

func (p *Provider) PersonDetails(ctx context.Context, identifier string) (media.PersonDetails, error) {
	var out media.PersonDetails
	id := strings.TrimSpace(identifier)
	if id == "" {
		return out, media.ErrNotFound
	}
	var resp artistBrowseResponse
	if err := p.post(ctx, "browse", map[string]any{"browseId": id}, &resp); err != nil {
		return out, err
	}
	header := resp.Header.MusicImmersiveHeaderRenderer
	if header == nil {
		return out, media.ErrNotFound
	}
	name := strings.TrimSpace(header.Title.String())
	if name == "" {
		return out, media.ErrNotFound
	}
	var thumbs []thumbnail
	thumbs = append(thumbs, header.Thumbnail.thumbs()...)
	thumbs = append(thumbs, resp.Microformat.MicroformatDataRenderer.Thumbnail.Thumbnails...)
	out = media.PersonDetails{
		Source:      media.YoutubeMusic,
		Identifier:  id,
		Name:        name,
		Description: strings.TrimSpace(header.Description.String()),
		Images:      imageURLs(thumbs),
		SourceURL:   "https://music.youtube.com/channel/" + url.PathEscape(id),
	}
	seen := map[string]bool{}
	for _, tab := range resp.Contents.SingleColumnBrowseResultsRenderer.Tabs {
		for _, sec := range tab.TabRenderer.Content.SectionListRenderer.Contents {
			if sec.MusicShelfRenderer == nil {
				continue
			}
			for _, entry := range sec.MusicShelfRenderer.Contents {
				r := entry.MusicResponsiveListItemRenderer
				if r == nil {
					continue
				}
				videoID := r.videoID()
				title := r.title()
				if videoID == "" || title == "" || seen[videoID] {
					continue
				}
				seen[videoID] = true
				out.Works = append(out.Works, media.PersonWork{
					Item: media.SearchItem{
						Lot:        media.Music,
						Source:     media.YoutubeMusic,
						Identifier: videoID,
						Title:      title,
						Image:      firstImage(r.Thumbnail.thumbs()),
					},
					Role: "Artist",
				})
			}
		}
	}
	return out, nil
}
