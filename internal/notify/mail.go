package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/db"
)

// Variables for tests: nil means the certificates of the system.
var (
	mailRoots *x509.CertPool
	tlsPort   = "465"
)

// sendMail talks to an SMTP server. Port 465 is encrypted from the start; on
// the others the connection is encrypted when the server offers it, and a
// password is never sent without that.
func sendMail(ctx context.Context, s map[string]string, subject, body string) error {
	host, port := strings.TrimSpace(s["smtp_server"]), or(s["smtp_port"], "587")
	if host == "" {
		return errors.New("the SMTP server is missing")
	}
	from, err := mail.ParseAddress(or(s["from"], s["smtp_user"]))
	if err != nil {
		return fmt.Errorf("the sender %q is not a mail address", or(s["from"], s["smtp_user"]))
	}
	to, err := mail.ParseAddressList(s["to"])
	if err != nil {
		return fmt.Errorf("the recipient %q is not a mail address", s["to"])
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer conn.Close()
	if t, ok := ctx.Deadline(); ok {
		conn.SetDeadline(t) // a server that says nothing
	}
	secure := &tls.Config{ServerName: host, RootCAs: mailRoots}
	if port == tlsPort {
		conn = tls.Client(conn, secure)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(secure); err != nil {
			return err
		}
	}
	if s["smtp_user"] != "" {
		if err := c.Auth(smtp.PlainAuth("", s["smtp_user"], s["smtp_password"], host)); err != nil {
			return err
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(mailText(from, to, subject, body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	c.Quit() // the server has the mail already
	return nil
}

func mailText(from *mail.Address, to []*mail.Address, subject, body string) []byte {
	var names []string
	for _, a := range to {
		names = append(names, a.String())
	}
	_, domain, _ := strings.Cut(from.Address, "@")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", from.String()},
		{"To", strings.Join(names, ", ")},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + db.NewID("mail") + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	q.Write([]byte(body))
	q.Close()
	return b.Bytes()
}
