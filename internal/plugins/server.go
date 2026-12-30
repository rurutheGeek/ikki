package plugins

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/rurutheGeek/ikki/internal/media"
)

// The part of a plugin that runs on the server: server.js. plugin.json says
// what it adds and which hosts it connects to, so that an administrator can
// decide before any of it runs.

var (
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
	hostPattern = regexp.MustCompile(`^(\*\.)?([a-z0-9_]([a-z0-9_-]*[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]*[a-z0-9])?(:[0-9]{1,5})?$`)
)

// Field is something to fill in: a setting of the plugin, or of one integration.
type Field struct {
	Name     string `json:"name"`
	Label    Text   `json:"label"`
	Type     string `json:"type"` // text | password | url | number | checkbox | file | code
	Required bool   `json:"required"`
}

// Source is a source of works.
type Source struct {
	ID   string      `json:"id"`
	Name Text        `json:"name"`
	Site string      `json:"site"`
	Lots []media.Lot `json:"lots"`
}

// Link is an integration, an importer or a notification platform.
type Link struct {
	ID     string  `json:"id"`
	Name   Text    `json:"name"`
	Kind   string  `json:"kind"`  // integrations: sink | yank | push
	Every  int     `json:"every"` // yank: minutes between two fetches
	Login  string  `json:"login"` // yank: where the user logs in first
	Fields []Field `json:"fields"`
}

// ServerPart is what server.js adds.
type ServerPart struct {
	Hosts         []string `json:"hosts"`
	Settings      []Field  `json:"settings"`
	Sources       []Source `json:"sources"`
	Integrations  []Link   `json:"integrations"`
	Importers     []Link   `json:"importers"`
	Notifications []Link   `json:"notifications"`
}

func (v *ServerPart) check(own []Lot) error {
	for _, h := range v.Hosts {
		if !hostPattern.MatchString(h) {
			return fmt.Errorf("hosts: %q is not a host such as api.example.com or *.example.com", h)
		}
	}
	if err := checkFields("settings", v.Settings, "text", "password", "url", "number", "checkbox"); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range v.Sources {
		x := &v.Sources[i]
		switch {
		case !namePattern.MatchString(x.ID) || seen[x.ID]:
			return errors.New("sources: every entry needs an id of its own")
		case x.Name.In("en") == "":
			return fmt.Errorf("sources: %s has no name", x.ID)
		case len(x.Lots) == 0:
			return fmt.Errorf("sources: %s has no lots", x.ID)
		case x.Site != "" && !isWeb(x.Site):
			return fmt.Errorf("sources: the site of %s must be a web address", x.ID)
		}
		seen[x.ID] = true
		for _, l := range x.Lots {
			if !l.Own() && !slices.ContainsFunc(own, func(x Lot) bool { return x.ID == l }) {
				return fmt.Errorf("sources: %s: there is no lot %q", x.ID, l)
			}
		}
	}
	for what, list := range map[string][]Link{"integrations": v.Integrations, "importers": v.Importers, "notifications": v.Notifications} {
		seen := map[string]bool{}
		for _, x := range list {
			if !namePattern.MatchString(x.ID) || seen[x.ID] {
				return fmt.Errorf("%s: every entry needs an id of its own", what)
			}
			seen[x.ID] = true
			if x.Name.In("en") == "" {
				return fmt.Errorf("%s: %s has no name", what, x.ID)
			}
			if what == "integrations" && !slices.Contains([]string{"sink", "yank", "push"}, x.Kind) {
				return fmt.Errorf("integrations: the kind of %s must be sink, yank or push", x.ID)
			}
			if x.Every < 0 || x.Every > 0 && x.Kind != "yank" {
				return fmt.Errorf("%s: every is for a yank, in minutes", what)
			}
			if x.Login != "" && (x.Kind != "yank" || !strings.HasPrefix(x.Login, "https://")) {
				return fmt.Errorf("%s: login is for a yank, and an https address", what)
			}
			types := []string{"text", "password", "url", "number"}
			if x.Login != "" {
				types = append(types, "code")
			}
			switch what {
			case "integrations":
				types = append(types, "checkbox")
			case "importers":
				types = append(types, "file")
			}
			if err := checkFields(what+": "+x.ID, x.Fields, types...); err != nil {
				return err
			}
		}
	}
	return nil
}

// Names that the forms of ikki use themselves.
var takenFields = []string{"source", "action", "provider", "id", "name", "min", "max", "never_pause", "lot", "description", "local"}

func checkFields(where string, fields []Field, types ...string) error {
	seen := map[string]bool{}
	for i := range fields {
		f := &fields[i]
		if f.Type == "" {
			f.Type = "text"
		}
		switch {
		case !namePattern.MatchString(f.Name) || seen[f.Name]:
			return fmt.Errorf("%s: every field needs a name of its own", where)
		case slices.Contains(takenFields, f.Name):
			return fmt.Errorf("%s: a field cannot have the name %q", where, f.Name)
		case f.Label.In("en") == "":
			return fmt.Errorf("%s: the field %s has no label", where, f.Name)
		case !slices.Contains(types, f.Type):
			return fmt.Errorf("%s: the type of %s must be one of %s", where, f.Name, strings.Join(types, ", "))
		}
		seen[f.Name] = true
	}
	return nil
}

func isWeb(s string) bool { return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") }

// State is what an administrator decided about the server part of a plugin.
type State struct {
	On     bool              `json:"on"`
	Hosts  []string          `json:"hosts,omitempty"` // those of plugin.json when it was allowed
	Local  []string          `json:"local,omitempty"` // addresses in the own network
	Values map[string]string `json:"values,omitempty"`
}

// Allows reports whether the server part of p may run. A version that wants to
// connect to more hosts has to be allowed again.
func (st State) Allows(p *Plugin) bool {
	if !st.On || !p.OnServer() {
		return false
	}
	for _, h := range p.Hosts {
		if !slices.Contains(st.Hosts, h) {
			return false
		}
	}
	return true
}

// Missing are the required settings that have no value.
func (st State) Missing(p *Plugin) []Field {
	var out []Field
	for _, f := range p.Settings {
		if f.Required && st.Values[f.Name] == "" {
			out = append(out, f)
		}
	}
	return out
}

// ParseLocal reads the addresses an administrator allows, one per line.
func ParseLocal(s string) ([]string, error) {
	var out []string
	for _, l := range strings.Fields(strings.ToLower(strings.ReplaceAll(s, ",", " "))) {
		l = strings.TrimPrefix(strings.TrimPrefix(l, "https://"), "http://")
		l = strings.TrimSuffix(l, "/")
		if !validLocal(l) {
			return nil, fmt.Errorf("%q is not an address such as 192.168.1.5:8080", l)
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out, nil
}

func validLocal(s string) bool {
	if strings.HasPrefix(s, "[") { // [fd00::5]:8080
		return regexp.MustCompile(`^\[[0-9a-f:.]+\](:[0-9]{1,5})?$`).MatchString(s)
	}
	return !strings.HasPrefix(s, "*") && hostPattern.MatchString(s)
}

// script is the server.js of a plugin.
func (s *Set) script(id string) (string, error) {
	b, err := s.File(id, "server.js")
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("the plugin has no server.js")
	}
	return string(b), err
}
