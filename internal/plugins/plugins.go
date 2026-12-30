// Package plugins finds, installs and serves plugins. A plugin is a folder with
// a plugin.json and the script and style that the browser loads for the users
// who turned the plugin on, and with a server.js that a process of its own runs
// once an administrator allowed it.
package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// API is the version of what plugins are given. It goes up when something a
// plugin may rely on is changed or taken away, not when something is added.
const API = 1

// maxFile bounds a single file of a plugin.
const maxFile = 10 << 20

var (
	idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

	ErrNotFound = errors.New("there is no such plugin")
	ErrNative   = errors.New("a part of ikki has this id")
)

// Text is a text in several languages. In plugin.json it is either a string or
// an object such as {"en": "Notes", "ja": "メモ"}.
type Text map[string]string

func (t *Text) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*t = Text{"en": one}
		return nil
	}
	m := map[string]string{}
	if err := json.Unmarshal(b, &m); err != nil {
		return errors.New("a text must be a string, or an object with a string for each language")
	}
	*t = m
	return nil
}

// In returns the text in a language, else in English, else in any language.
func (t Text) In(lang string) string {
	for _, l := range []string{lang, "en"} {
		if t[l] != "" {
			return t[l]
		}
	}
	langs := make([]string, 0, len(t))
	for l := range t {
		langs = append(langs, l)
	}
	slices.Sort(langs)
	for _, l := range langs {
		if t[l] != "" {
			return t[l]
		}
	}
	return ""
}

// Place is something a plugin adds to the interface. Places are declared, not
// made by the script, so that the page has its final layout from the start.
type Place struct {
	ID    string `json:"id"`
	Title Text   `json:"title"`
	Icon  string `json:"icon"` // pages: one of ikki's icons, or an .svg of the plugin
	Page  string `json:"page"` // home: the page that shows everything

	SVG string `json:"-"` // the content of the .svg
}

type Plugin struct {
	ID           string  `json:"id"`
	Name         Text    `json:"name"`
	Version      string  `json:"version"`
	Author       string  `json:"author"`
	Homepage     string  `json:"homepage"`
	API          int     `json:"api"`
	Pages        []Place `json:"pages"`
	Home         []Place `json:"home"`
	ItemTabs     []Place `json:"item_tabs"`
	QuickActions []Place `json:"quick_actions"`

	// Lots are the kinds of works the plugin adds.
	Lots []Lot `json:"lots"`

	// Records are the lists of an export that hold what the plugin keeps.
	Records []Record `json:"records"`

	ServerPart

	Native bool   `json:"-"` // a part of ikki itself, without files
	Script bool   `json:"-"` // has a main.js
	Style  bool   `json:"-"` // has a style.css
	Server bool   `json:"-"` // has a server.js
	GitHub Origin `json:"-"` // where it was added from
}

// Record is a list in an export whose entries the plugin keeps, each under the
// key "Name:id". Key is where the id is in an entry, such as "details.id".
type Record struct {
	Name   string `json:"name"`
	Key    string `json:"key"`
	Plugin string `json:"-"`
}

// OwnSections are the lists of an export that ikki reads itself.
var OwnSections = []string{"collections", "people", "metadata", "metadata_groups"}

var recordPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Records returns what the plugins declare. A name belongs to the first one.
func (s *Set) Records() []Record {
	var out []Record
	for _, p := range s.All() {
		for _, r := range p.Records {
			if !slices.ContainsFunc(out, func(x Record) bool { return x.Name == r.Name }) {
				r.Plugin = p.ID
				out = append(out, r)
			}
		}
	}
	return out
}

// InBrowser reports whether there is something for users to turn on.
func (p *Plugin) InBrowser() bool {
	return p.Script || p.Style || len(p.Lots) > 0 || p.Native && !p.OnServer()
}

// OnServer reports whether there is something for administrators to turn on.
func (p *Plugin) OnServer() bool {
	return p.Server || p.Native && len(p.Integrations)+len(p.Notifications) > 0
}

// DataKey is what the keys of kept data look like.
var DataKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,199}$`)

const DataKeyRule = "a key is 1 to 200 letters, digits and _ . : - and starts with a letter or digit"

// Page returns the page with this id, or nil.
func (p *Plugin) Page(id string) *Place {
	for i := range p.Pages {
		if p.Pages[i].ID == id {
			return &p.Pages[i]
		}
	}
	return nil
}

// Problem is a folder that is not a usable plugin.
type Problem struct{ Folder, Reason string }

// Set is the plugins of a server.
type Set struct {
	Native []*Plugin
	Dir    string // where installed plugins are; "" for none
	List   string // where the list of plugins to choose from is; "" for CommunityList
	Files  string // where single files of repositories come from; "" for GitHub
	Log    *slog.Logger
	Data   Data
	Runner Runner

	mu       sync.RWMutex
	list     []*Plugin
	problems []Problem
	states   map[string]State
	install  sync.Mutex // one change of Dir at a time
}

// Load reads the plugins again. It is cheap: only plugin.json and icons are read.
func (s *Set) Load() {
	var list []*Plugin
	var problems []Problem
	known := map[string]bool{}
	for _, p := range s.Native {
		list, known[p.ID] = append(list, p), true
	}
	if s.Dir != "" {
		fsys := os.DirFS(s.Dir)
		entries, err := fs.ReadDir(fsys, ".")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, Problem{s.Dir, err.Error()})
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || !isDir(fsys, name) {
				continue
			}
			sub, err := fs.Sub(fsys, name)
			var p *Plugin
			if err == nil {
				p, err = Read(sub)
			}
			switch {
			case err != nil:
			case p.ID != name:
				err = fmt.Errorf("the folder must have the name of the plugin's id, %q", p.ID)
			case known[p.ID]:
				err = ErrNative
			}
			if err != nil {
				problems = append(problems, Problem{name, err.Error()})
				continue
			}
			list = append(list, p)
		}
	}
	states := map[string]State{}
	for _, p := range list {
		if p.OnServer() && s.Data != nil {
			var st State
			if v, err := s.Data.Setting(context.Background(), stateKey(p.ID)); err == nil && v != "" {
				json.Unmarshal([]byte(v), &st)
			}
			states[p.ID] = st
		}
	}
	s.mu.Lock()
	news := !slices.Equal(problems, s.problems)
	s.list, s.problems, s.states = list, problems, states
	s.mu.Unlock()
	if s.Log != nil && news {
		for _, p := range problems {
			s.Log.Warn("plugin not loaded", "folder", p.Folder, "reason", p.Reason)
		}
	}
}

func stateKey(id string) string { return "plugin." + id }

// State is what an administrator decided about a plugin.
func (s *Set) State(id string) State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.states[id]
}

// SetState keeps a decision. A running process ends: it has the old settings.
func (s *Set) SetState(ctx context.Context, id string, st State) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := s.Data.SetSetting(ctx, stateKey(id), string(b)); err != nil {
		return err
	}
	s.mu.Lock()
	states := maps.Clone(s.states)
	states[id] = st
	s.states = states
	s.mu.Unlock()
	s.Stop(id)
	return nil
}

func isDir(fsys fs.FS, name string) bool {
	i, err := fs.Stat(fsys, name) // follows a link, for a plugin under development
	return err == nil && i.IsDir()
}

// All returns the plugins, those of ikki first.
func (s *Set) All() []*Plugin {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.list
}

func (s *Set) Problems() []Problem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.problems
}

// Get returns the plugin with this id, or nil.
func (s *Set) Get(id string) *Plugin {
	for _, p := range s.All() {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// File reads a file of a plugin. A name that leads out of its folder, by ".."
// or by a link, does not exist.
func (s *Set) File(id, name string) ([]byte, error) {
	p := s.Get(id)
	if p == nil || p.Native || !fs.ValidPath(name) {
		return nil, fs.ErrNotExist
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") { // .git and the like
			return nil, fs.ErrNotExist
		}
	}
	f, err := os.OpenInRoot(filepath.Join(s.Dir, id), filepath.FromSlash(name))
	if err != nil {
		return nil, fs.ErrNotExist
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil || !i.Mode().IsRegular() || i.Size() > maxFile {
		return nil, fs.ErrNotExist
	}
	return io.ReadAll(f)
}

// Read reads and checks the plugin in a folder.
func Read(fsys fs.FS) (*Plugin, error) {
	b, err := fs.ReadFile(fsys, "plugin.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("there is no plugin.json")
	}
	if err != nil {
		return nil, err
	}
	var p Plugin
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte("\ufeff")), &p); err != nil {
		return nil, fmt.Errorf("plugin.json: %w", err)
	}
	switch {
	case !idPattern.MatchString(p.ID) || slices.Contains([]string{"browse", "install", "remove"}, p.ID): // pages of the settings
		return nil, errors.New("plugin.json: id must be 1 to 63 lowercase letters, digits and hyphens")
	case p.Name.In("en") == "":
		return nil, errors.New("plugin.json: name is required")
	case p.Version == "":
		return nil, errors.New("plugin.json: version is required")
	case p.API < 1:
		return nil, errors.New("plugin.json: api is required")
	case p.API > API:
		return nil, fmt.Errorf("the plugin needs a newer ikki (plugin API %d; this one has %d)", p.API, API)
	case p.Homepage != "" && !isWeb(p.Homepage):
		return nil, errors.New("plugin.json: homepage must be a web address")
	}
	for kind, places := range map[string][]Place{"pages": p.Pages, "home": p.Home, "item_tabs": p.ItemTabs, "quick_actions": p.QuickActions} {
		seen := map[string]bool{}
		for i := range places {
			x := &places[i]
			if !idPattern.MatchString(x.ID) || seen[x.ID] {
				return nil, fmt.Errorf("plugin.json: %s: every entry needs an id of its own", kind)
			}
			seen[x.ID] = true
			if x.Title.In("en") == "" {
				return nil, fmt.Errorf("plugin.json: %s: %s has no title", kind, x.ID)
			}
			if x.Page != "" && p.Page(x.Page) == nil {
				return nil, fmt.Errorf("plugin.json: %s: there is no page %q", kind, x.Page)
			}
			if x.SVG, err = readIcon(fsys, x.Icon); err != nil {
				return nil, fmt.Errorf("plugin.json: %s: %w", kind, err)
			}
		}
	}
	for _, r := range p.Records {
		if !recordPattern.MatchString(r.Name) || slices.Contains(OwnSections, r.Name) {
			return nil, fmt.Errorf("plugin.json: records: the name %q cannot be used", r.Name)
		}
		if r.Key == "" {
			return nil, fmt.Errorf("plugin.json: records: %s has no key", r.Name)
		}
	}
	p.Script, p.Style, p.Server = isFile(fsys, "main.js"), isFile(fsys, "style.css"), isFile(fsys, "server.js")
	if !p.Script && !p.Style && !p.Server && len(p.Lots) == 0 {
		return nil, errors.New("there is no main.js, style.css or server.js, and plugin.json has no lots")
	}
	if err := p.checkLots(fsys); err != nil {
		return nil, fmt.Errorf("plugin.json: lots: %w", err)
	}
	if err := p.ServerPart.check(p.Lots); err != nil {
		return nil, fmt.Errorf("plugin.json: %w", err)
	}
	if v := p.ServerPart; !p.Server && len(v.Hosts)+len(v.Settings)+len(v.Sources)+len(v.Integrations)+len(v.Importers)+len(v.Notifications) > 0 {
		return nil, errors.New("plugin.json has something that needs a server.js")
	}
	p.GitHub = readOrigin(fsys)
	return &p, nil
}

// readIcon returns the content of an icon that is a file of the plugin.
func readIcon(fsys fs.FS, name string) (string, error) {
	if !strings.HasSuffix(name, ".svg") {
		return "", nil
	}
	svg, err := fs.ReadFile(fsys, name)
	if err != nil || len(svg) > 20<<10 {
		return "", fmt.Errorf("the icon %s cannot be read, or has more than 20 KB", name)
	}
	return string(svg), nil
}

func isFile(fsys fs.FS, name string) bool {
	i, err := fs.Stat(fsys, name)
	return err == nil && i.Mode().IsRegular()
}
