// Package jsrun runs the server.js of one plugin. It is only in the program
// ikki-plugin: the JavaScript engine would cost ikki itself memory even when no
// plugin uses it. The script has no files, no network and no processes. It asks
// ikki, which decides.
package jsrun

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"html"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/dop251/goja"

	"github.com/rurutheGeek/ikki/internal/plugins/wire"
)

//go:embed prelude.js
var prelude string

// Limits (variables for tests).
var (
	MaxMemory uint64 = 128 << 20
	MaxTurn          = 10 * time.Second // without giving way to anything else
)

type runtime struct {
	vm     *goja.Runtime
	run    goja.Callable
	turns  chan func()
	out    *writer
	asks   map[int64]asked
	lastID int64
	timers map[int64]*time.Timer
	busy   chan bool // tells the watchdog that a turn begins or ends
}

type asked struct{ ok, no goja.Callable }

// Main serves one plugin until the input ends. It returns the exit code.
func Main(in io.Reader, out io.Writer) int {
	debug.SetMemoryLimit(64 << 20)
	debug.SetGCPercent(50)
	// when memory runs out, the system should stop this process, not ikki
	os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0)

	dec := json.NewDecoder(bufio.NewReaderSize(in, 64<<10))
	var first wire.ToPlugin
	if err := dec.Decode(&first); err != nil || first.Start == nil {
		fmt.Fprintln(os.Stderr, "ikki starts this program for the plugins that have a server.js")
		return 2
	}
	w := newWriter(out)
	h := &runtime{turns: make(chan func(), 64), out: w, asks: map[int64]asked{}, timers: map[int64]*time.Timer{}, busy: make(chan bool)}
	go watchMemory()
	go h.watchTime()

	h.busy <- true
	err := h.start(first.Start)
	h.busy <- false
	if err != nil {
		// every call gets the reason
		msg := describe(err)
		for {
			var m wire.ToPlugin
			if dec.Decode(&m) != nil {
				return 0
			}
			if m.Call != nil {
				w.send(wire.FromPlugin{Result: &wire.Answer{ID: m.Call.ID, Error: &wire.Error{Message: "server.js: " + msg}}})
			}
		}
	}
	go func() {
		for {
			var m wire.ToPlugin
			if dec.Decode(&m) != nil {
				os.Exit(0) // ikki is gone or done with the plugin, whatever the script is doing
			}
			switch {
			case m.Call != nil:
				h.turns <- func() { h.call(m.Call) }
			case m.Answer != nil:
				h.turns <- func() { h.answer(m.Answer) }
			}
		}
	}()
	for f := range h.turns {
		h.busy <- true
		f()
		h.busy <- false
	}
	return 0
}

// watchMemory ends the process when the script holds too much.
func watchMemory() {
	m := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	for range time.Tick(20 * time.Millisecond) {
		metrics.Read(m)
		if m[0].Value.Uint64()-m[1].Value.Uint64() > MaxMemory {
			os.Exit(wire.ExitMemory)
		}
	}
}

// watchTime ends the process when a turn does not end.
func (h *runtime) watchTime() {
	t := time.NewTimer(time.Hour)
	t.Stop()
	for {
		select {
		case begins := <-h.busy:
			if begins {
				t.Reset(MaxTurn)
			} else {
				t.Stop()
			}
		case <-t.C:
			os.Exit(wire.ExitTime)
		}
	}
}

// writer sends messages without making the script wait for ikki to read them.
type writer struct {
	mu   sync.Mutex
	cond *sync.Cond
	list [][]byte
}

func newWriter(out io.Writer) *writer {
	w := &writer{}
	w.cond = sync.NewCond(&w.mu)
	go func() {
		for {
			w.mu.Lock()
			for len(w.list) == 0 {
				w.cond.Wait()
			}
			list := w.list
			w.list = nil
			w.mu.Unlock()
			for _, b := range list {
				if _, err := out.Write(b); err != nil {
					os.Exit(0)
				}
			}
		}
	}()
	return w
}

func (w *writer) send(m wire.FromPlugin) {
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	w.mu.Lock()
	w.list = append(w.list, append(b, '\n'))
	w.mu.Unlock()
	w.cond.Signal()
}

func (h *runtime) start(s *wire.Start) error {
	h.vm = goja.New()
	h.vm.SetMaxCallStackSize(2000)
	settings, _ := json.Marshal(s.Settings)
	if s.Settings == nil {
		settings = []byte("{}")
	}
	vm := h.vm
	native := map[string]any{
		"version": s.Version, "lang": s.Lang, "settings": string(settings),
		"ask": h.ask, "log": h.log,
		"setTimeout": h.setTimeout, "clearTimeout": h.clearTimeout,
		"url": parseURL, "text": plainText, "hash": h.hash,
		"encode": func(t string) goja.ArrayBuffer { return vm.NewArrayBuffer([]byte(t)) },
		"decode": h.decode,
		"btoa": func(t string) string {
			b := make([]byte, 0, len(t))
			for _, r := range t {
				if r > 255 {
					panic(vm.NewTypeError("btoa: only characters up to U+00FF"))
				}
				b = append(b, byte(r))
			}
			return base64.StdEncoding.EncodeToString(b)
		},
		"atob": func(t string) string {
			b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(t), "="))
			if err != nil {
				panic(vm.NewTypeError("atob: this is not base64"))
			}
			r := make([]rune, len(b))
			for i, c := range b {
				r[i] = rune(c)
			}
			return string(r)
		},
	}
	f, err := vm.RunScript("ikki", prelude)
	if err != nil {
		return err
	}
	setup, _ := goja.AssertFunction(f)
	run, err := setup(goja.Undefined(), vm.ToValue(native))
	if err != nil {
		return err
	}
	h.run, _ = goja.AssertFunction(run)
	_, err = vm.RunScript("server.js", strings.TrimPrefix(s.Script, "\ufeff"))
	return err
}

// describe says what went wrong, with the line of the script.
func describe(err error) string {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return strings.TrimSpace(ex.String())
	}
	return err.Error()
}

func (h *runtime) call(c *wire.Call) {
	fail := func(e wire.Error) { h.out.send(wire.FromPlugin{Result: &wire.Answer{ID: c.ID, Error: &e}}) }
	var file goja.Value = goja.Undefined()
	if c.HasFile {
		file = h.bytes(c.File)
	}
	ok := func(v string) {
		h.out.send(wire.FromPlugin{Result: &wire.Answer{ID: c.ID, Value: json.RawMessage(v)}})
	}
	no := func(msg string, status, retry float64, stack string) {
		if stack != "" {
			h.log(stack)
		}
		fail(wire.Error{Message: cut(msg, 1000), Status: int(status), RetryAfter: int(retry)})
	}
	vm := h.vm
	if _, err := h.run(goja.Undefined(), vm.ToValue(c.ID), vm.ToValue(c.Kind), vm.ToValue(c.Name), vm.ToValue(string(c.Args)), file, vm.ToValue(ok), vm.ToValue(no)); err != nil {
		fail(wire.Error{Message: cut(describe(err), 1000)})
	}
}

// bytes gives the script something to read as text or as bytes. Neither copy
// is made before it is asked for.
func (h *runtime) bytes(b []byte) goja.Value {
	return h.vm.ToValue(map[string]any{
		"text":   func() string { return strings.TrimPrefix(validText(b), "\ufeff") },
		"buffer": func() goja.ArrayBuffer { return h.vm.NewArrayBuffer(bytes.Clone(b)) },
	})
}

func validText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return strings.ToValidUTF8(string(b), "\ufffd")
}

func (h *runtime) ask(what, args string, body goja.Value, ok, no goja.Callable) {
	h.lastID++
	a := wire.Ask{ID: h.lastID, Do: what, Args: json.RawMessage(args)}
	if body != nil && !goja.IsUndefined(body) {
		a.Body = toBytes(body)
	}
	h.asks[a.ID] = asked{ok, no}
	h.out.send(wire.FromPlugin{Ask: &a})
}

func toBytes(v goja.Value) []byte {
	switch x := v.Export().(type) {
	case goja.ArrayBuffer:
		return bytes.Clone(x.Bytes())
	case []byte: // a Uint8Array
		return bytes.Clone(x)
	default:
		return []byte(v.String())
	}
}

func (h *runtime) answer(a *wire.Answer) {
	x, ok := h.asks[a.ID]
	if !ok {
		return
	}
	delete(h.asks, a.ID)
	if e := a.Error; e != nil {
		v := h.vm.NewGoError(errors.New(e.Message))
		v.Set("message", e.Message)
		if e.Status != 0 {
			v.Set("status", e.Status)
		}
		x.no(goja.Undefined(), v)
		return
	}
	var value goja.Value = goja.Undefined()
	if a.Value != nil {
		value = h.vm.ToValue(string(a.Value))
	}
	x.ok(goja.Undefined(), value, h.bytes(a.Body))
}

const maxTimers = 10000

func (h *runtime) setTimeout(f goja.Callable, ms float64) int64 {
	if len(h.timers) >= maxTimers {
		panic(h.vm.NewTypeError("too many timers"))
	}
	h.lastID++
	id := h.lastID
	h.timers[id] = time.AfterFunc(time.Duration(min(max(ms, 0), 3.6e6)*float64(time.Millisecond)), func() {
		h.turns <- func() {
			if h.timers[id] == nil {
				return
			}
			delete(h.timers, id)
			if _, err := f(goja.Undefined()); err != nil {
				h.log(describe(err))
			}
		}
	})
	return id
}

func (h *runtime) clearTimeout(id float64) {
	if t := h.timers[int64(id)]; t != nil {
		t.Stop()
		delete(h.timers, int64(id))
	}
}

func (h *runtime) log(s string) { h.out.send(wire.FromPlugin{Log: cut(s, 2000)}) }

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (h *runtime) decode(v goja.Value, encoding string) string {
	b := toBytes(v)
	if o, ok := v.(*goja.Object); ok { // a view shows a part of its buffer
		if buf, ok := o.Get("buffer").(*goja.Object); ok {
			if whole, ok := buf.Export().(goja.ArrayBuffer); ok {
				at, n := int(o.Get("byteOffset").ToInteger()), int(o.Get("byteLength").ToInteger())
				if at >= 0 && n >= 0 && at+n <= len(whole.Bytes()) {
					b = whole.Bytes()[at : at+n]
				}
			}
		}
	}
	switch encoding {
	case "utf-8", "utf8":
		return strings.TrimPrefix(validText(b), "\ufeff")
	case "utf-16le", "utf-16":
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
		}
		return strings.TrimPrefix(string(utf16.Decode(u)), "\ufeff")
	}
	panic(h.vm.NewTypeError("TextDecoder: only utf-8 and utf-16le"))
}

func (h *runtime) hash(algorithm string, data goja.Value, key goja.Value) string {
	var f func() hash.Hash
	switch strings.ReplaceAll(strings.ToLower(algorithm), "-", "") {
	case "md5":
		f = md5.New
	case "sha1":
		f = sha1.New
	case "sha256":
		f = sha256.New
	case "sha512":
		f = sha512.New
	default:
		panic(h.vm.NewTypeError("hash: only md5, sha1, sha256 and sha512"))
	}
	x := f()
	if key != nil && !goja.IsUndefined(key) {
		x = hmac.New(f, toBytes(key))
	}
	x.Write(toBytes(data))
	return hex.EncodeToString(x.Sum(nil))
}

func parseURL(s, base string) map[string]string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	if base != "" {
		b, err := url.Parse(base)
		if err != nil {
			return nil
		}
		u = b.ResolveReference(u)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil
	}
	hash := u.EscapedFragment()
	if hash != "" {
		hash = "#" + hash
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return map[string]string{"protocol": strings.ToLower(u.Scheme) + ":", "hostname": host, "port": u.Port(), "pathname": path, "search": u.RawQuery, "hash": hash}
}

var (
	breaks = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|h[1-6]|tr)>`)
	hidden = regexp.MustCompile(`(?is)<(script|style)\b.*?</(script|style)>`)
	tags   = regexp.MustCompile(`<[^>]*>`)
	blanks = regexp.MustCompile(`[ \t\x{00a0}]*\n[ \t\x{00a0}]*(\n[ \t\x{00a0}]*)+`)
)

// plainText turns the HTML of a description into text.
func plainText(s string) string {
	s = hidden.ReplaceAllString(s, "")
	s = breaks.ReplaceAllString(s, "\n")
	s = html.UnescapeString(tags.ReplaceAllString(s, ""))
	return strings.TrimSpace(blanks.ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n"))
}
