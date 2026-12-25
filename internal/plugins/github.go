package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
)

// Origin is the place on GitHub a plugin was added from.
type Origin struct {
	Repo   string `json:"repo,omitempty"`   // owner/name
	Ref    string `json:"ref,omitempty"`    // a branch or tag; "" is the default branch
	Path   string `json:"path,omitempty"`   // a folder of the repository
	Commit string `json:"commit,omitempty"` // what is installed
}

// originFile is where the origin is kept, in the plugin's folder.
const originFile = ".ikki-origin.json"

func readOrigin(fsys fs.FS) Origin {
	var o Origin
	if b, err := fs.ReadFile(fsys, originFile); err == nil {
		json.Unmarshal(b, &o)
	}
	return o
}

// URL is the page of the origin.
func (o Origin) URL() string {
	if o.Repo == "" {
		return ""
	}
	u := "https://github.com/" + o.Repo
	if o.Ref != "" || o.Path != "" {
		ref := o.Ref
		if ref == "" {
			ref = "HEAD"
		}
		u += "/tree/" + ref
		if o.Path != "" {
			u += "/" + o.Path
		}
	}
	return u
}

// ShortCommit is how GitHub shows a commit.
func (o Origin) ShortCommit() string { return o.Commit[:min(len(o.Commit), 7)] }

var (
	repoPart = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)

	ErrNotGitHub = errors.New("this is not the address of a repository, such as https://github.com/owner/name")
	ErrNoChange  = errors.New("this is the newest version")
)

// ParseGitHub reads the address of a repository, or of a branch or folder in
// it (…/tree/main/folder).
func ParseGitHub(s string) (Origin, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(strings.TrimPrefix(strings.ToLower(u.Host), "www."), "github.com") {
		return Origin{}, ErrNotGitHub
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return Origin{}, ErrNotGitHub
	}
	parts[1] = strings.TrimSuffix(parts[1], ".git")
	for _, p := range parts {
		if !repoPart.MatchString(p) || p == "." || p == ".." {
			return Origin{}, ErrNotGitHub
		}
	}
	o := Origin{Repo: parts[0] + "/" + parts[1]}
	switch {
	case len(parts) == 2:
	case parts[2] == "tree" && len(parts) >= 4:
		o.Ref, o.Path = parts[3], strings.Join(parts[4:], "/")
		if o.Ref == "HEAD" {
			o.Ref = ""
		}
	default:
		return Origin{}, ErrNotGitHub
	}
	return o, nil
}

// gitHub is where archives come from (a variable for tests).
var gitHub = "https://github.com"

var gitHubClient = &http.Client{Timeout: 2 * time.Minute}

// download gets the newest state of an origin as a zip, and its commit.
func (o Origin) download(ctx context.Context) ([]byte, error) {
	ref := o.Ref
	if ref == "" {
		ref = "HEAD"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gitHub+"/"+o.Repo+"/archive/"+ref+".zip", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", media.UserAgent)
	resp, err := gitHubClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("GitHub has no public repository %s with this branch", o.Repo)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxZip+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxZip {
		return nil, fmt.Errorf("the repository is larger than %d MB", MaxZip>>20)
	}
	return b, nil
}

// InstallGitHub adds a plugin from GitHub.
func (s *Set) InstallGitHub(ctx context.Context, address string) (*Plugin, error) {
	o, err := ParseGitHub(address)
	if err != nil {
		return nil, err
	}
	return s.fromGitHub(ctx, o, "")
}

// Update gets the newest version of a plugin from where it was added, or
// returns ErrNoChange.
func (s *Set) Update(ctx context.Context, id string) (*Plugin, error) {
	p := s.Get(id)
	if p == nil || p.GitHub.Repo == "" {
		return nil, ErrNotFound
	}
	return s.fromGitHub(ctx, p.GitHub, id)
}

func (s *Set) fromGitHub(ctx context.Context, o Origin, id string) (*Plugin, error) {
	b, err := o.download(ctx)
	if err != nil {
		return nil, err
	}
	return s.installZip(bytes.NewReader(b), int64(len(b)), &o, id)
}

// writeOrigin replaces what the zip may have had under that name.
func writeOrigin(dir string, o *Origin) error {
	name := filepath.Join(dir, originFile)
	if err := os.RemoveAll(name); err != nil || o == nil {
		return err
	}
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return os.WriteFile(name, b, 0o640)
}

// cleanPath is a folder in an archive, "" or with a slash at its end.
func cleanPath(p string) string {
	if p = path.Clean("/" + p)[1:]; p == "" {
		return ""
	}
	return p + "/"
}
