package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/rurutheGeek/ikki/internal/media"
	"github.com/rurutheGeek/ikki/internal/plugins/wire"
	"github.com/rurutheGeek/ikki/internal/providers/common"
)

// How a script connects. It names an address; ikki checks that the plugin may
// reach it, on every redirect too, and looks at the address it really leads to.

const (
	maxAnswer    = 10 << 20 // bytes of an answer
	maxRequest   = 10 << 20
	fetchTimeout = 30 * time.Second
	maxFetches   = 8 // at a time, per plugin
)

// guard decides where one plugin may connect to.
type guard struct {
	hosts []string        // from plugin.json
	local []string        // allowed by an administrator, in the own network too
	given func() []string // addresses in the settings of running calls
	// anyAddress lets tests reach their servers on this computer.
	anyAddress bool
}

// address is host:port of a URL, in lower case and always with a port.
func address(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), port)
}

// matches compares host:port with an entry. An entry without a port means the
// usual two.
func matches(entry, addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	eh, ep, err := net.SplitHostPort(entry)
	if err != nil {
		eh, ep = strings.Trim(entry, "[]"), ""
	}
	if ep != port && (ep != "" || port != "80" && port != "443") {
		return false
	}
	if rest, ok := strings.CutPrefix(eh, "*."); ok {
		return strings.HasSuffix(host, "."+rest)
	}
	return eh == host
}

func (g *guard) isLocal(addr string) bool {
	return slices.ContainsFunc(g.local, func(e string) bool { return matches(e, addr) })
}

func (g *guard) check(u *url.URL) error {
	if u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return fmt.Errorf("%q is not a web address", common.Redact(u.String()))
	}
	addr := address(u)
	ok := func(list []string) bool {
		return slices.ContainsFunc(list, func(e string) bool { return matches(e, addr) })
	}
	if ok(g.hosts) || ok(g.local) || g.given != nil && slices.Contains(g.given(), addr) {
		return nil
	}
	return fmt.Errorf("the plugin may not connect to %s: it is not in the hosts of its plugin.json", strings.TrimSuffix(strings.TrimSuffix(addr, ":443"), ":80"))
}

// Besides what net/netip knows: shared addresses of providers (also used by
// Tailscale), and IPv6 forms that lead to an IPv4 address.
var privateNets = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("fec0::/10"),
}

func isPrivate(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if a.IsPrivate() || !a.IsGlobalUnicast() { // loopback, link-local, multicast, unspecified
		return true
	}
	return slices.ContainsFunc(privateNets, func(p netip.Prefix) bool { return p.Contains(a) })
}

// homeError is an address in the own network that nobody allowed.
type homeError string

func (e homeError) Error() string {
	return string(e) + " is in the own network: an administrator has to allow it in the settings of the plugin"
}

func (g *guard) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	if !g.anyAddress && !g.isLocal(strings.ToLower(addr)) {
		// here the name is already looked up: a name that leads home is caught
		d.Control = func(_, to string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(to)
			if err != nil || isPrivate(ap.Addr()) {
				return homeError(addr)
			}
			return nil
		}
	}
	return d.DialContext(ctx, network, addr)
}

func (g *guard) client() *http.Client {
	return &http.Client{
		Timeout: fetchTimeout,
		Transport: &http.Transport{DialContext: g.dial, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 2,
			IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 10 * time.Second},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return g.check(r.URL)
		},
	}
}

type fetchArgs struct {
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
	Redirect string            `json:"redirect"`
}

type fetched struct {
	Status  int               `json:"status"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// fetch makes one request for a script.
func (g *guard) fetch(ctx context.Context, c *http.Client, raw json.RawMessage, body []byte) (*wire.Answer, error) {
	var a fetchArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if len(body) > maxRequest {
		return nil, errors.New("fetch: the body is larger than 10 MB")
	}
	req, err := http.NewRequestWithContext(ctx, a.Method, a.URL, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("fetch: this is not a web address")
	}
	if err := g.check(req.URL); err != nil {
		return nil, err
	}
	if len(body) == 0 {
		req.Body, req.ContentLength = nil, 0
	}
	req.Header.Set("User-Agent", media.UserAgent)
	for k, v := range a.Headers {
		req.Header.Set(k, v)
	}
	if a.Redirect == "manual" {
		one := *c
		one.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		c = &one
	}
	resp, err := c.Do(req)
	if err != nil {
		var home homeError
		if errors.As(err, &home) {
			return nil, home
		}
		var ue *url.Error
		if errors.As(err, &ue) { // the address may hold a key
			return nil, fmt.Errorf("%s: %w", strings.TrimSuffix(strings.TrimSuffix(address(req.URL), ":443"), ":80"), ue.Err)
		}
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxAnswer {
		return nil, errors.New("fetch: the answer is larger than 10 MB")
	}
	out := fetched{Status: resp.StatusCode, URL: resp.Request.URL.String(), Headers: map[string]string{}}
	for k, v := range resp.Header {
		out.Headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	v, err := json.Marshal(out)
	return &wire.Answer{Value: v, Body: b}, err
}
