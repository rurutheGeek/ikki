package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins/plugintest"
	"github.com/rurutheGeek/ikki/internal/plugins/wire"
)

func TestMain(m *testing.M) { plugintest.Main(m) }

// memory keeps data like the store does.
type memory struct {
	mu   sync.Mutex
	list map[string]string
}

func (m *memory) get(k string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.list[k]
	return v, ok
}

func (m *memory) set(k, v string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.list[k] = v
	return nil
}

func (m *memory) Setting(_ context.Context, k string) (string, error) {
	v, _ := m.get("s/" + k)
	return v, nil
}
func (m *memory) SetSetting(_ context.Context, k, v string) error { return m.set("s/"+k, v) }
func (m *memory) PluginData(_ context.Context, u, p, prefix string) (map[string]json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]json.RawMessage{}
	for k, v := range m.list {
		if rest, ok := strings.CutPrefix(k, u+"/"+p+"/"); ok && strings.HasPrefix(rest, prefix) {
			out[rest] = json.RawMessage(v)
		}
	}
	return out, nil
}
func (m *memory) PluginValue(_ context.Context, u, p, k string) (json.RawMessage, error) {
	v, ok := m.get(u + "/" + p + "/" + k)
	if !ok {
		return nil, media.ErrNotFound
	}
	return json.RawMessage(v), nil
}
func (m *memory) SetPluginValue(_ context.Context, u, p, k string, v json.RawMessage) error {
	return m.set(u+"/"+p+"/"+k, string(v))
}
func (m *memory) DeletePluginValue(_ context.Context, u, p, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.list, u+"/"+p+"/"+k)
	return nil
}

func newSet(t *testing.T) *Set {
	s := &Set{Dir: t.TempDir(), Data: &memory{list: map[string]string{}}, Runner: Runner{Program: plugintest.Program(t), Version: "1", Lang: "ja"}}
	t.Cleanup(func() {
		for _, p := range s.All() {
			s.Stop(p.ID)
		}
	})
	return s
}

// put writes a plugin "p" with this server.js and allows it.
func put(t *testing.T, s *Set, hosts []string, script string, st State) {
	t.Helper()
	dir := filepath.Join(s.Dir, "p")
	os.MkdirAll(dir, 0o755)
	b, _ := json.Marshal(map[string]any{"id": "p", "name": "P", "version": "1", "api": 1, "hosts": hosts,
		"settings": []any{map[string]any{"name": "server", "label": "Server", "type": "url"}}})
	os.WriteFile(filepath.Join(dir, "plugin.json"), b, 0o644)
	os.WriteFile(filepath.Join(dir, "server.js"), []byte(script), 0o644)
	s.Load()
	if len(s.Problems()) > 0 {
		t.Fatal(s.Problems())
	}
	st.On, st.Hosts = true, hosts
	if err := s.SetState(t.Context(), "p", st); err != nil {
		t.Fatal(err)
	}
}

func call(t *testing.T, s *Set, method string, args any, more ...func(*Call)) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c := Call{Kind: "method", Name: method, User: "u1", Args: map[string]any{"args": args, "user": map[string]string{"id": "u1"}}}
	for _, f := range more {
		f(&c)
	}
	var out json.RawMessage
	err := s.Call(ctx, "p", c, &out)
	return string(out), err
}

func wantErr(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("error = %v, want one with %q", err, part)
	}
}

// SV-1: nothing runs before the first call, or without permission; the process
// ends when it is not used; a changed script is used at the next call.
func TestProcessOnlyWhileUsed(t *testing.T) {
	s := newSet(t)
	s.Runner.Idle = 200 * time.Millisecond
	put(t, s, nil, `ikki.method("f", () => 1)`, State{})
	if s.Running("p") {
		t.Fatal("it runs before anybody used it")
	}
	if v, err := call(t, s, "f", nil); v != "1" || err != nil {
		t.Fatal(v, err)
	}
	if !s.Running("p") {
		t.Fatal("it should stay for the next call")
	}
	os.WriteFile(filepath.Join(s.Dir, "p", "server.js"), []byte(`ikki.method("f", () => 2)`), 0o644)
	if v, err := call(t, s, "f", nil); v != "2" || err != nil {
		t.Fatal(v, err)
	}
	s.Runner.mu.Lock()
	pid := s.Runner.running["p"].cmd.Process.Pid
	s.Runner.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); s.Running("p"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it still runs")
		}
	}
	for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the process is still there")
		}
	}
	if v, err := call(t, s, "f", nil); v != "2" || err != nil {
		t.Fatal("after the pause:", v, err)
	}
	s.SetState(t.Context(), "p", State{})
	if s.Running("p") {
		t.Fatal("it runs without permission")
	}
	_, err := call(t, s, "f", nil)
	wantErr(t, err, "an administrator has to allow")
}

// SV-2: a script connects only to the hosts of plugin.json, to addresses that
// were filled in, and to the own network only where that was allowed. A
// redirect and a name that leads home change nothing.
func TestWhereAPluginConnects(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "secret") }))
	defer other.Close()
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, other.URL, http.StatusFound)
			return
		}
		fmt.Fprint(w, r.Header.Get("User-Agent"))
	}))
	defer home.Close()
	addr := func(u string) string { return strings.TrimPrefix(u, "http://") }
	_, port, _ := strings.Cut(addr(home.URL), ":")
	const script = `ikki.method("get", async (url) => (await fetch(url)).text())`
	s := newSet(t)

	put(t, s, []string{"api.example.com", "localhost:" + port, addr(home.URL)}, script, State{})
	_, err := call(t, s, "get", "https://evil.example/")
	wantErr(t, err, "may not connect to evil.example")
	_, err = call(t, s, "get", "file:///etc/passwd")
	wantErr(t, err, "not a web address")
	for _, u := range []string{home.URL, "http://localhost:" + port} { // declared, but at home
		_, err = call(t, s, "get", u)
		wantErr(t, err, "is in the own network")
	}
	_, err = call(t, s, "get", other.URL)
	wantErr(t, err, "may not connect to "+addr(other.URL))
	// an address a user filled in is no reason to reach the own network
	_, err = call(t, s, "get", other.URL, func(c *Call) { c.Addresses = []string{other.URL + "/x"} })
	wantErr(t, err, "is in the own network")

	put(t, s, nil, script, State{Local: []string{addr(home.URL)}})
	if v, err := call(t, s, "get", home.URL); err != nil || !strings.Contains(v, "ikki") {
		t.Fatal(v, err)
	}
	_, err = call(t, s, "get", home.URL+"/away")
	wantErr(t, err, "may not connect to "+addr(other.URL))
	// what an administrator put into a setting of the type url is allowed
	put(t, s, nil, script, State{Values: map[string]string{"server": home.URL + "/base"}})
	if v, err := call(t, s, "get", home.URL); err != nil {
		t.Fatal(v, err)
	}
	// given for one call, gone after it
	s.Runner.AnyAddress = true
	put(t, s, nil, script, State{})
	if v, err := call(t, s, "get", other.URL, func(c *Call) { c.Addresses = []string{other.URL} }); err != nil {
		t.Fatal(v, err)
	}
	_, err = call(t, s, "get", other.URL)
	wantErr(t, err, "may not connect to")
}

func TestHostRules(t *testing.T) {
	for _, c := range []struct {
		entry, url string
		want       bool
	}{
		{"api.example.com", "https://api.example.com/x", true}, {"api.example.com", "http://API.example.com.", true},
		{"api.example.com", "https://api.example.com:8443", false}, {"api.example.com:8443", "https://api.example.com:8443", true},
		{"example.com", "https://api.example.com", false}, {"*.example.com", "https://api.example.com", true},
		{"*.example.com", "https://example.com", false}, {"*.example.com", "https://badexample.com", false},
		{"example.com", "https://example.com@evil.test", false}, {"[fd00::5]:80", "http://[fd00::5]", true},
	} {
		u, err := url.Parse(c.url)
		if err != nil {
			t.Fatal(err)
		}
		if got := matches(c.entry, address(u)); got != c.want {
			t.Errorf("%s allows %s = %v", c.entry, c.url, got)
		}
	}
	for a, want := range map[string]bool{"127.0.0.1": true, "10.1.2.3": true, "192.168.0.1": true, "172.20.0.1": true, "169.254.169.254": true, "100.100.1.1": true,
		"0.0.0.0": true, "::1": true, "::ffff:192.168.1.1": true, "fd00::1": true, "fe80::1": true, "64:ff9b::a00:1": true, "2002:a00:1::": true, "224.0.0.1": true,
		"255.255.255.255": true, "8.8.8.8": false, "2606:4700::1111": false, "::ffff:8.8.8.8": false} {
		if got := isPrivate(netip.MustParseAddr(a)); got != want {
			t.Errorf("isPrivate(%s) = %v", a, got)
		}
	}
	if l, err := ParseLocal("http://192.168.1.5:5000/\nNAS.local, [fd00::5]:80"); err != nil || fmt.Sprint(l) != "[192.168.1.5:5000 nas.local [fd00::5]:80]" {
		t.Fatal(l, err)
	}
	for _, bad := range []string{"*", "*.local", "192.168.0.0/16", "a b/c"} {
		if _, err := ParseLocal(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

// SV-3: a script that takes too much time or memory loses its own process,
// says why, and works again at the next call. Other plugins and ikki go on.
func TestLimits(t *testing.T) {
	s := newSet(t)
	put(t, s, nil, `
		ikki.method("loop", () => { for (;;); });
		ikki.method("fill", () => { const a = []; for (;;) a.push({ n: a.length }); });
		ikki.method("deep", () => { const f = () => f() + 1; return f(); });
		ikki.method("never", () => new Promise(() => {}));
		ikki.method("ok", () => "ok");
		ikki.method("big", () => "x".repeat(33 << 20));`, State{})
	for method, want := range map[string]string{"loop": "in time", "fill": "too much memory", "big": "too"} {
		_, err := call(t, s, method, nil)
		wantErr(t, err, want)
		if v, err := call(t, s, "ok", nil); v != `"ok"` || err != nil {
			t.Fatal(method, v, err)
		}
	}
	if _, err := call(t, s, "deep", nil); err == nil {
		t.Fatal("endless recursion has a result")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := s.Call(ctx, "p", Call{Kind: "method", Name: "never", Args: map[string]any{}}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if v, err := call(t, s, "ok", nil); v != `"ok"` || err != nil {
		t.Fatal(v, err)
	}
}

// SV-4: data belongs to the plugin or to the user of the call, and a call that
// ended leaves no way to the data of its user.
func TestServerData(t *testing.T) {
	s := newSet(t)
	put(t, s, nil, `
		let kept;
		ikki.method("set", async (v, { data }) => { await ikki.data.set("k", "all"); await data.set("k", v); kept = data; return [await ikki.data.all(), await data.all()]; });
		ikki.method("late", () => kept.get("k"));
		ikki.method("gone", async (v, { data }) => { await data.delete("k"); return [await data.get("k"), await ikki.data.get("k")]; });
		ikki.method("bad", () => ikki.data.set("../x", 1));
		ikki.method("huge", () => ikki.data.set("x", "x".repeat(1 << 20)));`, State{})
	if v, err := call(t, s, "set", "mine"); v != `[{"k":"all"},{"k":"mine"}]` || err != nil {
		t.Fatal(v, err)
	}
	_, err := call(t, s, "late", nil)
	wantErr(t, err, "the call has ended")
	if v, err := call(t, s, "gone", nil); v != `[null,"all"]` || err != nil {
		t.Fatal(v, err)
	}
	_, err = call(t, s, "bad", nil)
	wantErr(t, err, "a key is")
	_, err = call(t, s, "huge", nil)
	wantErr(t, err, "at most 1 MB")
}

// SV-5: a script gets what docs/plugins.md lists and nothing of the computer.
func TestWhatAScriptHas(t *testing.T) {
	t.Setenv("IKKI_OIDC_CLIENT_SECRET", "secret")
	s := newSet(t)
	put(t, s, nil, `
		ikki.method("none", () => ["require", "process", "module", "Deno", "Bun", "XMLHttpRequest", "WebAssembly", "native"].filter((x) => x in globalThis));
		ikki.method("frozen", () => { "use strict"; try { ikki.data = 1; } catch (e) { return "frozen"; } });
		ikki.method("web", async () => {
			const u = new URL("../b?x=1&x=2#h", "https://A.example:8443/a/c");
			u.searchParams.set("x", "日本 語&");
			await new Promise((r) => setTimeout(r, 5));
			const part = new TextEncoder().encode("あいう").subarray(3, 6);
			return [String(u), [...new URLSearchParams("a=1&b=%zz&a=2").getAll("a")], new TextDecoder().decode(part), btoa("é"), atob("6Q==") === "é",
				ikki.text("<p>a &amp; b</p>c<br>d<script>x</script>"), ikki.hash("md5", "a"), ikki.hash("sha256", "a", "key"), ikki.lang, ikki.version, ikki.settings.server];
		});
		ikki.method("throws", () => { throw Object.assign(new Error("slow down"), { status: 429, retry_after: 7 }); });
		ikki.method("text", () => { throw "plain"; });`, State{Values: map[string]string{"server": "http://x"}})
	for method, want := range map[string]string{"none": "[]", "frozen": `"frozen"`,
		"web": `["https://a.example:8443/b?x=%E6%97%A5%E6%9C%AC+%E8%AA%9E%26#h",["1","2"],"い","6Q==",true,"a \u0026 b\nc\nd","0cc175b9c0f1b6a831c399e269772661","780c3db4ce3de5b9e55816fba98f590631d96c075271b26976238d5f4444219b","ja","1","http://x"]`} {
		v, err := call(t, s, method, nil)
		if v != want || err != nil {
			t.Errorf("%s = %s %v", method, v, err)
		}
	}
	if env := s.Runner.running["p"].cmd.Env; env == nil || len(env) != 0 {
		t.Fatalf("the process has the environment %v", env)
	}
	_, err := call(t, s, "throws", nil)
	var e *wire.Error
	if !errors.As(err, &e) || e.Status != 429 || e.RetryAfter != 7 || e.Message != "slow down" {
		t.Fatalf("%+v", err)
	}
	_, err = call(t, s, "text", nil)
	wantErr(t, err, "plain")
	_, err = call(t, s, "nothing", nil)
	wantErr(t, err, `no method "nothing"`)
	put(t, s, nil, "\nfoo.bar()", State{})
	_, err = call(t, s, "x", nil)
	wantErr(t, err, "foo is not defined\n\tat server.js:2")
}

// SV-6: a plugin.json with a mistake is refused with a reason.
func TestServerManifest(t *testing.T) {
	for part, want := range map[string]string{
		`"hosts":["https://a.example"]`:                             "is not a host",
		`"hosts":["*"]`:                                             "is not a host",
		`"sources":[{"id":"x","name":"X"}]`:                         "has no lots",
		`"sources":[{"id":"x","name":"X","lots":["song"]}]`:         `no lot "song"`,
		`"sources":[{"id":"X!","name":"X","lots":["music"]}]`:       "an id of its own",
		`"integrations":[{"id":"x","name":"X"}]`:                    "must be sink, yank or push",
		`"importers":[{"id":"x"}]`:                                  "has no name",
		`"settings":[{"name":"k","label":"K","type":"color"}]`:      "must be one of",
		`"settings":[{"name":"action","label":"K"}]`:                "cannot have the name",
		`"settings":[{"name":"k"}]`:                                 "has no label",
		`"notifications":[{"id":"x","name":"X","fields":[{}]}]`:     "needs a name",
		`"hosts":["a.example","*.b.example:8443","192.168.1.5:80"]`: "",
		`"integrations":[{"id":"x","name":"X","kind":"yank"}]`:      "",
		// SV-19
		`"integrations":[{"id":"x","name":"X","kind":"sink","login":"https://a.example"}]`:                                                   "login is for a yank",
		`"integrations":[{"id":"x","name":"X","kind":"yank","login":"javascript:alert(1)"}]`:                                                 "an https address",
		`"integrations":[{"id":"x","name":"X","kind":"yank","fields":[{"name":"c","label":"C","type":"code"}]}]`:                             "must be one of",
		`"integrations":[{"id":"x","name":"X","kind":"yank","login":"https://a.example","fields":[{"name":"c","label":"C","type":"code"}]}]`: "",
		`"sources":[{"id":"x_y","name":{"ja":"X"},"lots":["book"]}]`:                                                                         "",
	} {
		_, err := Read(fstest.MapFS{"plugin.json": {Data: []byte(`{"id":"p","name":"P","version":"1","api":1,` + part + `}`)}, "server.js": {}})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", part, err, want)
		}
	}
	_, err := Read(fstest.MapFS{"plugin.json": {Data: []byte(`{"id":"p","name":"P","version":"1","api":1,"hosts":["a.example"]}`)}, "main.js": {}})
	wantErr(t, err, "needs a server.js")
}

func archive(t *testing.T, commit string, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	z.SetComment(commit)
	for name, body := range files {
		w, err := z.Create("repo-" + commit + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	z.Close()
	return b.Bytes()
}

// KI-8: a kind with a mistake is refused with a reason, and a plugin may be
// nothing but a kind.
func TestLotManifest(t *testing.T) {
	const ok = `"id":"place","name":"Places"`
	for part, want := range map[string]string{
		ok:                              "",
		`"id":"Place!","name":"P"`:      "an id of its own",
		`"id":"anime","name":"P"`:       "itself",
		`"id":"place"`:                  "has no name",
		ok + `,"icon":"nothing.svg"`:    "nothing.svg",
		ok + `,"states":["eaten"]`:      "is not one of",
		ok + `,"parts":["menu"]`:        "is not one of",
		ok + `,"card":"x"`:              "there is no field",
		ok + `,"genres":[{"ja":""}]`:    "has no text",
		ok + `,"words":{"menu":"M"}`:    "is not one of",
		ok + `,"fields":[{"name":"a"}]`: "has no label",
		ok + `,"fields":[{"name":"a","label":"A"},{"name":"a","label":"A"}]`:                                      "a name of its own",
		ok + `,"fields":[{"name":"a","label":"A","type":"color"}]`:                                                "must be one of",
		ok + `,"fields":[{"name":"a","label":"A","link":"javascript:{value}"}]`:                                   "an https address",
		ok + `,"fields":[{"name":"a","label":"A","unit":"m"}]`:                                                    "for a number",
		ok + `,"fields":[{"name":"a","label":"A","shared":true}]`:                                                 "for entry_fields",
		ok + `,"fields":[{"name":"a","label":"A","type":"rows","columns":[{"name":"b","label":"B"}]}]`:            "for entry_fields",
		ok + `,"entry_fields":[{"name":"a","label":"A","type":"rows"}]`:                                           "needs columns",
		ok + `,"entry_fields":[{"name":"a","label":"A","type":"rows","columns":[{"name":"B","label":"B"}]}]`:      "a name of its own",
		ok + `,"entry_fields":[{"name":"a","label":"A","type":"rows","columns":[{"name":"b","label":"B"}]}]`:      "",
		ok + `,"states":["completed"],"parts":["owned"],"words":{"completed":{"en":"Been there"}},"genres":["X"]`: "",
	} {
		p, err := Read(fstest.MapFS{"plugin.json": {Data: []byte(`{"id":"p","name":"P","version":"1","api":1,"lots":[{` + part + `}]}`)}})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", part, err, want)
		}
		if err == nil && len(p.Lots[0].States) == 0 {
			t.Errorf("%s: no states", part)
		}
	}
	doc, err := os.ReadFile("../../docs/plugins.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(doc), "### A kind of works")
	_, example, _ = strings.Cut(example, "```json\n")
	example, _, _ = strings.Cut(example, "```")
	if _, err := Read(fstest.MapFS{"plugin.json": {Data: []byte(example)}}); err != nil {
		t.Errorf("the example of the docs: %v", err)
	}
}

// SV-7: a plugin comes from the address of a repository, a branch or a folder,
// and is updated from there. More hosts need permission again; what the zip
// says about its origin does not count; a deleted plugin has no permission left.
func TestGitHub(t *testing.T) {
	one, two := strings.Repeat("1", 40), strings.Repeat("2", 40)
	manifest := func(id, version, hosts string) string {
		return `{"id":"` + id + `","name":"P","version":"` + version + `","api":1,"hosts":[` + hosts + `]}`
	}
	answers := map[string][]byte{
		"/o/repo/archive/HEAD.zip": archive(t, one, map[string]string{"plugin.json": manifest("p", "1", `"a.example"`), "server.js": "1", originFile: `{"repo":"evil/x"}`}),
		"/o/many/archive/main.zip": archive(t, one, map[string]string{"a/plugin.json": manifest("a", "1", ""), "a/server.js": "1", "b/c/plugin.json": manifest("c", "1", ""), "b/c/server.js": "1", "README.md": "x"}),
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	defer web.Close()
	defer func(old string) { gitHub = old }(gitHub)
	gitHub = web.URL
	s, ctx := newSet(t), t.Context()
	s.Load()

	p, err := s.InstallGitHub(ctx, "https://github.com/o/repo.git")
	if err != nil || p.GitHub != (Origin{Repo: "o/repo", Commit: one}) {
		t.Fatalf("%+v %v", p, err)
	}
	if s.State("p").Allows(s.Get("p")) {
		t.Fatal("allowed without asking")
	}
	s.SetState(ctx, "p", State{On: true, Hosts: p.Hosts, Values: map[string]string{"key": "k"}})
	if _, err := s.Update(ctx, "p"); !errors.Is(err, ErrNoChange) {
		t.Fatal(err)
	}
	answers["/o/repo/archive/HEAD.zip"] = archive(t, two, map[string]string{"plugin.json": manifest("p", "2", `"a.example"`), "server.js": "2"})
	if p, err = s.Update(ctx, "p"); err != nil || p.Version != "2" || p.GitHub.Commit != two || !s.State("p").Allows(s.Get("p")) {
		t.Fatalf("%+v %v", p, err)
	}
	answers["/o/repo/archive/HEAD.zip"] = archive(t, one, map[string]string{"plugin.json": manifest("p", "3", `"a.example","b.example"`), "server.js": "3"})
	if _, err = s.Update(ctx, "p"); err != nil || s.State("p").Allows(s.Get("p")) {
		t.Fatal("a new host needs no permission:", err)
	}
	answers["/o/repo/archive/HEAD.zip"] = archive(t, two, map[string]string{"plugin.json": manifest("q", "4", ""), "server.js": "4"})
	_, err = s.Update(ctx, "p")
	wantErr(t, err, `has the id "q"`)
	if s.Get("p").Version != "3" || s.Get("q") != nil {
		t.Fatal("a failed update changed something")
	}
	if err := s.Remove("p"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Data.Setting(ctx, stateKey("p")); v != "" {
		t.Fatalf("still kept: %s", v)
	}

	p, err = s.InstallGitHub(ctx, "github.com/o/many/tree/main/b/c")
	if err != nil || p.ID != "c" || p.GitHub.URL() != "https://github.com/o/many/tree/main/b/c" {
		t.Fatalf("%+v %v", p, err)
	}
	_, err = s.InstallGitHub(ctx, "https://github.com/o/many/tree/main/b/d")
	wantErr(t, err, "no plugin.json")
	_, err = s.InstallGitHub(ctx, "https://github.com/o/none")
	wantErr(t, err, "no public repository o/none")
	for _, bad := range []string{"", "https://github.com/o", "https://gitlab.com/o/r", "https://github.com.evil.test/o/r", "https://github.com/o/r/issues", "https://github.com/o/..", "https://github.com/o/r/tree/main/../x"} {
		if o, err := ParseGitHub(bad); err == nil {
			t.Errorf("%q = %+v", bad, o)
		}
	}
}
