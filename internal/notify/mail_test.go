package notify

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"
)

// mailServer is an SMTP server for one connection. It answers what it was told.
func mailServer(t *testing.T, mode string) (port string, got chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = x509.ParseCertificate(der)
	mailRoots = x509.NewCertPool()
	mailRoots.AddCert(c)
	t.Cleanup(func() { mailRoots, tlsPort = nil, "465"; l.Close() })
	conf := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	got = make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { conn.Close() }()
		if mode == "silent" {
			io.Copy(io.Discard, conn) // until the client gives up
			return
		}
		secure := mode == "tls"
		if secure {
			conn = tls.Server(conn, conf)
		}
		var log strings.Builder
		r := bufio.NewReader(conn)
		say := func(s string) { io.WriteString(conn, s+"\r\n") }
		say("220 test")
		for data := false; ; {
			line, err := r.ReadString('\n')
			if err != nil {
				got <- log.String()
				return
			}
			switch log.WriteString(line); {
			case data:
				if line == ".\r\n" {
					data = false
					say("250 ok")
				}
			case strings.HasPrefix(line, "EHLO"):
				if !secure {
					say("250-STARTTLS")
				}
				say("250 AUTH PLAIN")
			case line == "STARTTLS\r\n":
				say("220 go")
				conn = tls.Server(conn, conf)
				r, secure = bufio.NewReader(conn), true
			case strings.HasPrefix(line, "AUTH"):
				if mode == "refuse" {
					say("535 wrong password")
				} else {
					say("235 ok")
				}
			case line == "DATA\r\n":
				data = true
				say("354 go")
			case line == "QUIT\r\n":
				say("221 bye")
			default:
				say("250 ok")
			}
		}
	}()
	_, port, _ = net.SplitHostPort(l.Addr().String())
	if tlsPort = "465"; mode == "tls" {
		tlsPort = port
	}
	return port, got
}

func mailSettings(port string) map[string]string {
	return map[string]string{"smtp_server": "127.0.0.1", "smtp_port": port, "smtp_user": "me@a.test", "smtp_password": "p", "to": "b@a.test, Carol <c@a.test>"}
}

// NO-4: mail goes out over STARTTLS and over port 465, readable in any language.
func TestMail(t *testing.T) {
	for _, mode := range []string{"starttls", "tls"} {
		t.Run(mode, func(t *testing.T) {
			port, got := mailServer(t, mode)
			body := "犬さんが「葬送のフリーレン」を評価しました\nhttp://ikki.test/item/x?a=1\n." + strings.Repeat("長", 400)
			if err := Send(t.Context(), "email", mailSettings(port), "新着\r\nBcc: evil@a.test", body); err != nil {
				t.Fatal(err)
			}
			log := <-got
			for _, want := range []string{"MAIL FROM:<me@a.test>", "RCPT TO:<b@a.test>\r\n", "RCPT TO:<c@a.test>\r\n"} {
				if !strings.Contains(log, want) {
					t.Errorf("no %q in %s", want, log)
				}
			}
			if mode == "starttls" && strings.Index(log, "AUTH") < strings.Index(log, "STARTTLS") {
				t.Error("the password went out before the encryption")
			}
			_, raw, _ := strings.Cut(log, "DATA\r\n")
			m, err := mail.ReadMessage(strings.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
			if subject != "新着\r\nBcc: evil@a.test" || m.Header.Get("Bcc") != "" {
				t.Errorf("subject %q, bcc %q", subject, m.Header.Get("Bcc"))
			}
			if d, err := m.Header.Date(); err != nil || time.Since(d) > time.Minute {
				t.Error("date", d, err)
			}
			b, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
			if text := strings.ReplaceAll(string(b), "\r\n", "\n"); !strings.HasPrefix(text, strings.Replace(body, "\n.", "\n..", 1)) && !strings.HasPrefix(text, body) {
				t.Errorf("body %q", text)
			}
		})
	}
}

// NO-5: what goes wrong is told, and a server that says nothing does not hold ikki up.
func TestMailErrors(t *testing.T) {
	port, _ := mailServer(t, "refuse")
	if err := Send(t.Context(), "email", mailSettings(port), "x", "y"); err == nil || !strings.Contains(err.Error(), "wrong password") {
		t.Fatal(err)
	}
	port, _ = mailServer(t, "silent")
	old := sendTimeout
	sendTimeout = 300 * time.Millisecond
	defer func() { sendTimeout = old }()
	start := time.Now()
	if err := Send(t.Context(), "email", mailSettings(port), "x", "y"); err == nil || time.Since(start) > 5*time.Second {
		t.Fatal(err, time.Since(start))
	}
	for name, change := range map[string][2]string{"recipient": {"to", "nobody"}, "sender": {"from", "x"}, "server": {"smtp_server", ""}} {
		s := mailSettings("1")
		s[change[0]] = change[1]
		if err := Send(t.Context(), "email", s, "x", "y"); err == nil || !strings.Contains(err.Error(), name) {
			t.Error(name, err)
		}
	}
}
