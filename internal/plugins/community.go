package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

// CommunityList is the list of plugins to choose from. It is read only when an
// administrator opens the page that shows it. The plugins on it are in
// repositories of their own.
const CommunityList = "https://raw.githubusercontent.com/rurutheGeek/ikki-plugins/main/plugins.json"

const (
	maxList     = 2 << 20
	ourself     = "rurutheGeek"   // whose plugins are the official ones
	versionTime = 5 * time.Second // for asking about all versions
)

const gitHubFiles = "https://raw.githubusercontent.com"

// Listed is a plugin of the list.
type Listed struct {
	ID          string `json:"id"`
	Name        Text   `json:"name"`
	Description Text   `json:"description"`
	Author      string `json:"author"`
	GitHub      string `json:"github"` // an address that InstallGitHub takes
	Ikki        string `json:"ikki"`   // the first version of ikki it works with

	Version  string  `json:"-"` // what its repository has now; "" when unknown
	Official bool    `json:"-"`
	TooNew   bool    `json:"-"` // for this ikki
	Have     *Plugin `json:"-"` // it is installed
}

var listClient = &http.Client{Timeout: 15 * time.Second}

// Community reads the list. Entries that cannot be used are left out.
func (s *Set) Community(ctx context.Context) ([]Listed, error) {
	address := s.List
	if address == "" {
		address = CommunityList
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", media.UserAgent)
	resp, err := listClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxList+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxList {
		return nil, errors.New("the list is too large")
	}
	out, err := s.readList(b)
	if err == nil {
		s.versions(ctx, out)
	}
	return out, err
}

// versions asks the repositories of the plugins for their versions. The list
// does not have them: it would need a change for every new one.
func (s *Set) versions(ctx context.Context, list []Listed) {
	ctx, cancel := context.WithTimeout(ctx, versionTime)
	defer cancel()
	var wg sync.WaitGroup
	free := make(chan struct{}, 8)
	for i := range list {
		wg.Go(func() {
			free <- struct{}{}
			defer func() { <-free }()
			v, err := s.newest(ctx, list[i])
			if err != nil && s.Log != nil {
				s.Log.Info("the version of a plugin on the list", "id", list[i].ID, "err", err)
			}
			list[i].Version = v
		})
	}
	wg.Wait()
}

func (s *Set) newest(ctx context.Context, x Listed) (string, error) {
	o, err := ParseGitHub(x.GitHub)
	if err != nil {
		return "", err
	}
	files, ref := s.Files, o.Ref
	if files == "" {
		files = gitHubFiles
	}
	if ref == "" {
		ref = "HEAD"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, files+"/"+o.Repo+"/"+ref+"/"+cleanPath(o.Path)+"plugin.json", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", media.UserAgent)
	resp, err := listClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	var p struct{ ID, Version string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxList)).Decode(&p); err != nil {
		return "", err
	}
	if p.ID != x.ID {
		return "", fmt.Errorf("the plugin there has the id %q", p.ID)
	}
	if len(p.Version) > 40 {
		return "", errors.New("the version is too long to show")
	}
	return p.Version, nil
}

func (s *Set) readList(b []byte) ([]Listed, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, errors.New("the list of plugins cannot be read")
	}
	out := []Listed{}
	seen := map[string]bool{}
	for _, r := range raw {
		var x Listed
		if json.Unmarshal(r, &x) != nil || !idPattern.MatchString(x.ID) || seen[x.ID] || x.Name.In("en") == "" {
			continue
		}
		o, err := ParseGitHub(x.GitHub)
		if err != nil {
			continue
		}
		seen[x.ID] = true
		owner, _, _ := strings.Cut(o.Repo, "/")
		x.Official = strings.EqualFold(owner, ourself)
		x.GitHub, x.TooNew, x.Have = o.URL(), older(s.Runner.Version, x.Ikki), s.Get(x.ID)
		out = append(out, x)
	}
	return out, nil
}

// older reports whether version a, such as "0.1.34", is before b. A version
// that is not made of numbers, such as "dev", is before none.
func older(a, b string) bool {
	x, ok := numbers(a)
	y, ok2 := numbers(b)
	if !ok || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return false
}

func numbers(v string) (out [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) > len(out) {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
