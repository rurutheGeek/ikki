package plugins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins/wire"
)

// Every server.js runs in a process of its own (the program ikki-plugin). It
// starts with the first call and ends when nobody has called for a while, so a
// plugin that is not used costs no memory. A script that goes too far takes
// only its own process with it.

// Data is what ikki keeps for plugins. userID "" is what all of a plugin shares.
type Data interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	PluginData(ctx context.Context, userID, pluginID, prefix string) (map[string]json.RawMessage, error)
	PluginValue(ctx context.Context, userID, pluginID, key string) (json.RawMessage, error)
	SetPluginValue(ctx context.Context, userID, pluginID, key string, value json.RawMessage) error
	DeletePluginValue(ctx context.Context, userID, pluginID, key string) error
}

// Runner is how the server parts run.
type Runner struct {
	Program string // path of ikki-plugin; "" looks beside ikki
	Version string // of ikki
	Lang    string // the server's default language
	Idle    time.Duration
	// AnyAddress lets tests reach their servers on this computer.
	AnyAddress bool

	mu      sync.Mutex
	running map[string]*process
}

const (
	defaultIdle = time.Minute
	maxLine     = 32 << 20 // of what a process says
	maxAsks     = 64       // of a process at a time
	maxLogs     = 500      // lines of a process
)

var errStopped = errors.New("the plugin was stopped")

type process struct {
	set    *Set
	id     string
	script string
	cmd    *exec.Cmd
	in     io.WriteCloser
	guard  *guard
	client *http.Client
	ctx    context.Context
	cancel context.CancelFunc
	send   sync.Mutex

	// guarded by mu
	mu     sync.Mutex
	lastID int64
	calls  map[int64]*running
	end    error // why it ended
	idle   *time.Timer
}

type running struct {
	done  chan *wire.Answer
	user  string
	given []string
	keep  func(json.RawMessage) error
}

// Call is a call of a function of server.js.
type Call struct {
	Kind, Name string
	Args       any
	User       string // whose data it gets
	File       []byte // nil for none
	// Addresses are URLs that the user filled in. The script may connect there,
	// though to the own network only when an administrator allowed that.
	Addresses []string
	// Keep replaces the session of an integration, when the script gets a new
	// one while it runs. nil when it has none.
	Keep func(json.RawMessage) error
}

// Call runs a function of a plugin's server.js and reads its result into out.
func (s *Set) Call(ctx context.Context, id string, c Call, out any) error {
	p := s.Get(id)
	if p == nil {
		return ErrNotFound
	}
	if !s.State(id).Allows(p) {
		return errors.New("an administrator has to allow the plugin to run on the server")
	}
	args, err := json.Marshal(c.Args)
	if err != nil {
		return err
	}
	r := &running{done: make(chan *wire.Answer, 1), user: c.User, keep: c.Keep}
	for _, a := range c.Addresses {
		if u, err := url.Parse(strings.TrimSpace(a)); err == nil && u.Host != "" {
			r.given = append(r.given, address(u))
		}
	}
	pr, callID, err := s.begin(p, r)
	if err != nil {
		return err
	}
	defer pr.finish(callID)
	pr.say(wire.ToPlugin{Call: &wire.Call{ID: callID, Kind: c.Kind, Name: c.Name, Args: args, File: c.File, HasFile: c.File != nil}})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case a := <-r.done:
		if a.Error != nil {
			return a.Error
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(a.Value, out); err != nil {
			return fmt.Errorf("%s %s: the answer cannot be used: %w", c.Kind, c.Name, err)
		}
		return nil
	}
}

// begin finds or starts the process of a plugin and adds a call to it.
func (s *Set) begin(p *Plugin, r *running) (*process, int64, error) {
	script, err := s.script(p.ID)
	if err != nil {
		return nil, 0, err
	}
	rn := &s.Runner
	rn.mu.Lock()
	defer rn.mu.Unlock()
	if pr := rn.running[p.ID]; pr != nil {
		if id, ok := pr.add(r, script); ok {
			return pr, id, nil
		}
	}
	pr, err := s.start(p, script)
	if err != nil {
		return nil, 0, err
	}
	if rn.running == nil {
		rn.running = map[string]*process{}
	}
	rn.running[p.ID] = pr
	id, ok := pr.add(r, script)
	if !ok {
		return nil, 0, pr.end
	}
	return pr, id, nil
}

// add reports false when the process cannot take calls: it ended, or it has
// nothing to do and its script changed.
func (pr *process) add(r *running, script string) (int64, bool) {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	if pr.end == nil && len(pr.calls) == 0 && pr.script != script {
		pr.stopLocked(errStopped)
	}
	if pr.end != nil {
		return 0, false
	}
	pr.idle.Stop()
	pr.lastID++
	pr.calls[pr.lastID] = r
	return pr.lastID, true
}

func (pr *process) finish(id int64) {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	delete(pr.calls, id)
	if len(pr.calls) == 0 && pr.end == nil {
		pr.idle.Reset(pr.set.idle())
	}
}

func (s *Set) idle() time.Duration {
	if s.Runner.Idle > 0 {
		return s.Runner.Idle
	}
	return defaultIdle
}

// Program is the path of ikki-plugin, "" when it is missing.
func (r *Runner) program() string {
	if r.Program != "" {
		return r.Program
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "ikki-plugin"+filepath.Ext(exe))
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// CanRun reports whether this server has the program that runs server.js.
func (r *Runner) CanRun() bool { return r.program() != "" }

func (s *Set) start(p *Plugin, script string) (*process, error) {
	program := s.Runner.program()
	if program == "" {
		return nil, errors.New("the program ikki-plugin is not beside ikki")
	}
	st := s.State(p.ID)
	ctx, cancel := context.WithCancel(context.Background())
	pr := &process{set: s, id: p.ID, script: script, calls: map[int64]*running{}, ctx: ctx, cancel: cancel}
	pr.guard = &guard{hosts: p.Hosts, local: append([]string{}, st.Local...), given: pr.given, anyAddress: s.Runner.AnyAddress}
	for _, f := range p.Settings { // an administrator filled these in
		if u, err := url.Parse(strings.TrimSpace(st.Values[f.Name])); f.Type == "url" && err == nil && u.Host != "" {
			pr.guard.local = append(pr.guard.local, address(u))
		}
	}
	pr.client = pr.guard.client()
	pr.cmd = exec.Command(program)
	pr.cmd.Env = []string{} // ikki's own has keys and passwords
	pr.cmd.Dir = string(filepath.Separator)
	var stderr tail
	pr.cmd.Stderr = &stderr
	in, err := pr.cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := pr.cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	pr.in = in
	if err := pr.cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	pr.idle = time.AfterFunc(s.idle(), func() {
		pr.mu.Lock()
		defer pr.mu.Unlock()
		if len(pr.calls) == 0 {
			pr.stopLocked(errStopped)
		}
	})
	go pr.read(out, &stderr)
	pr.say(wire.ToPlugin{Start: &wire.Start{Script: script, Version: s.Runner.Version, Lang: s.Runner.Lang, Settings: st.Values}})
	return pr, nil
}

// tail keeps the end of what a process writes to its standard error.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 2000 {
		t.b = bytes.Clone(t.b[len(t.b)-2000:])
	}
	return len(p), nil
}

func (pr *process) given() []string {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	var out []string
	for _, r := range pr.calls {
		out = append(out, r.given...)
	}
	return out
}

func (pr *process) say(m wire.ToPlugin) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	pr.send.Lock()
	defer pr.send.Unlock()
	pr.in.Write(append(b, '\n')) // when it fails, read notices the end
}

// read handles what the process says, until it ends.
func (pr *process) read(out io.Reader, stderr *tail) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	asks := make(chan struct{}, maxAsks)
	fetches := make(chan struct{}, maxFetches)
	logs := 0
	for sc.Scan() {
		var m wire.FromPlugin
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			break
		}
		if m.Log != "" && pr.set.Log != nil {
			if logs++; logs <= maxLogs {
				pr.set.Log.Info("plugin", "id", pr.id, "says", m.Log)
			}
		}
		if a := m.Result; a != nil {
			pr.mu.Lock()
			if r := pr.calls[a.ID]; r != nil {
				select {
				case r.done <- a:
				default: // answered already
				}
			}
			pr.mu.Unlock()
		}
		if a := m.Ask; a != nil {
			asks <- struct{}{}
			go func() {
				defer func() { <-asks }()
				pr.say(wire.ToPlugin{Answer: pr.answer(a, fetches)})
			}()
		}
	}
	tooLong := errors.Is(sc.Err(), bufio.ErrTooLong)
	pr.cmd.Process.Kill() // already gone, unless it said something unusable
	pr.cmd.Wait()
	err := errors.New("the plugin ended unexpectedly")
	switch code := pr.cmd.ProcessState.ExitCode(); {
	case tooLong:
		err = errors.New("the plugin's answer is too large")
	case code == wire.ExitMemory:
		err = errors.New("the plugin used too much memory and was stopped")
	case code == wire.ExitTime:
		err = errors.New("the plugin did not finish in time and was stopped")
	}
	pr.mu.Lock()
	wanted := pr.end != nil
	pr.stopLocked(err)
	pr.mu.Unlock()
	if !wanted && pr.set.Log != nil {
		stderr.mu.Lock()
		pr.set.Log.Warn("plugin stopped", "id", pr.id, "err", err, "stderr", string(stderr.b))
		stderr.mu.Unlock()
	}
}

// stopLocked ends the process and every call that waits for it.
func (pr *process) stopLocked(why error) {
	if pr.end != nil {
		return
	}
	pr.end = why
	pr.idle.Stop()
	pr.cancel()
	go pr.in.Close() // the process ends with its input; a full pipe must not hold this up
	pr.client.CloseIdleConnections()
	for _, r := range pr.calls {
		select {
		case r.done <- &wire.Answer{Error: &wire.Error{Message: why.Error()}}:
		default:
		}
	}
	kill := pr.cmd.Process
	time.AfterFunc(2*time.Second, func() { kill.Kill() })
}

// Stop ends the process of a plugin, if there is one.
func (s *Set) Stop(id string) {
	s.Runner.mu.Lock()
	defer s.Runner.mu.Unlock()
	if pr := s.Runner.running[id]; pr != nil {
		pr.mu.Lock()
		pr.stopLocked(errStopped)
		pr.mu.Unlock()
		delete(s.Runner.running, id)
	}
}

// Running reports whether a plugin has a process now.
func (s *Set) Running(id string) bool {
	s.Runner.mu.Lock()
	defer s.Runner.mu.Unlock()
	pr := s.Runner.running[id]
	if pr == nil {
		return false
	}
	pr.mu.Lock()
	defer pr.mu.Unlock()
	return pr.end == nil
}

// answer does what a script asked for.
func (pr *process) answer(a *wire.Ask, fetches chan struct{}) *wire.Answer {
	out, err := &wire.Answer{}, error(nil)
	if a.Do == "fetch" {
		fetches <- struct{}{}
		out, err = pr.guard.fetch(pr.ctx, pr.client, a.Args, a.Body)
		<-fetches
	} else {
		out.Value, err = pr.data(a)
	}
	if err != nil {
		out = &wire.Answer{Error: &wire.Error{Message: err.Error()}}
	}
	out.ID = a.ID
	return out
}

const (
	maxValue   = 1 << 20
	maxSession = 64 << 10
)

// data reads and changes what the plugin keeps.
func (pr *process) data(a *wire.Ask) (json.RawMessage, error) {
	var in struct {
		Scope int64           `json:"scope"` // 0, or the call whose user is meant
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(a.Args, &in); err != nil {
		return nil, err
	}
	if a.Do == "session.keep" {
		pr.mu.Lock()
		r := pr.calls[in.Scope]
		pr.mu.Unlock()
		switch {
		case r == nil || r.keep == nil:
			return nil, errors.New("keep: the call has ended")
		case len(in.Value) > maxSession:
			return nil, errors.New("keep: a session has at most 64 KB")
		}
		return nil, r.keep(in.Value)
	}
	user := ""
	if in.Scope != 0 {
		pr.mu.Lock()
		if r := pr.calls[in.Scope]; r != nil {
			user = r.user
		}
		pr.mu.Unlock()
		if user == "" {
			return nil, errors.New("data: the call has ended")
		}
	}
	if a.Do != "data.all" && !DataKey.MatchString(in.Key) {
		return nil, errors.New("data: " + DataKeyRule)
	}
	d := pr.set.Data
	switch a.Do {
	case "data.get":
		v, err := d.PluginValue(pr.ctx, user, pr.id, in.Key)
		if errors.Is(err, media.ErrNotFound) {
			return json.RawMessage("null"), nil
		}
		return v, err
	case "data.set":
		if len(in.Value) > maxValue {
			return nil, errors.New("data: a value has at most 1 MB")
		}
		return nil, d.SetPluginValue(pr.ctx, user, pr.id, in.Key, in.Value)
	case "data.delete":
		return nil, d.DeletePluginValue(pr.ctx, user, pr.id, in.Key)
	case "data.all":
		all, err := d.PluginData(pr.ctx, user, pr.id, in.Key)
		if err != nil {
			return nil, err
		}
		return json.Marshal(all)
	}
	return nil, fmt.Errorf("ikki does not know %q", a.Do)
}
