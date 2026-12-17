// Package smtptest is an in-process SMTP relay for tests: STARTTLS with a
// self-signed certificate, AUTH PLAIN and LOGIN, refusals per recipient,
// and the mail it accepted. The campaign sender's tests point a real
// mailsend.SMTPSender at it.
package smtptest

import (
	"bufio"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/mailsend"
)

// Mail is one message the relay accepted.
type Mail struct {
	From, To, Data string
}

// Server is the fake relay. User and Password are what AUTH accepts;
// Reject maps a recipient to the reply line RCPT TO gets.
type Server struct {
	User, Password string
	Reject         map[string]string

	ln    net.Listener
	tls   *tls.Config
	pool  *x509.CertPool
	mechs string
	noTLS bool

	mu       sync.Mutex
	mails    []Mail
	authed   []string
	sawTLS   bool
	commands []string
}

// New starts a relay on 127.0.0.1 that the test closes.
func New(t testing.TB) *Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "smtp.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"},
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{ln: ln, mechs: "PLAIN LOGIN", User: "AKIA", Password: "secret", Reject: map[string]string{},
		tls: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}}
	s.pool = x509.NewCertPool()
	s.pool.AddCert(cert)
	go s.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

// Config is the relay's settings for a mailsend.SMTPSender that trusts it.
func (s *Server) Config() mailsend.Config {
	return mailsend.Config{Host: "127.0.0.1", Port: s.ln.Addr().(*net.TCPAddr).Port, User: s.User, Password: s.Password,
		TLSConfig: &tls.Config{RootCAs: s.pool, MinVersion: tls.VersionTLS12}, Timeout: 5 * time.Second}
}

// Sender is a mailsend.SMTPSender pointed at the relay.
func (s *Server) Sender() *mailsend.SMTPSender { return mailsend.NewSMTPSender(s.Config()) }

// Mails is what the relay accepted so far.
func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.mails...)
}

// SetReject refuses a recipient with a reply line ("550 5.1.1 no such user").
func (s *Server) SetReject(to, line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Reject[to] = line
}

func (s *Server) rejection(to string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.Reject[to]
	return l, ok
}

func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(c)
	}
}

func (s *Server) handle(conn net.Conn) {
	defer conn.Close()
	ss := &session{srv: s, conn: conn, r: bufio.NewReader(conn), w: bufio.NewWriter(conn)}
	ss.reply("220 fake ESMTP")
	for {
		line := ss.read()
		if line == "" {
			return
		}
		s.mu.Lock()
		s.commands = append(s.commands, strings.SplitN(line, " ", 2)[0])
		s.mu.Unlock()
		if !ss.command(line) {
			return
		}
	}
}

// session is one client's dialogue with the fake relay.
type session struct {
	srv           *Server
	conn          net.Conn
	r             *bufio.Reader
	w             *bufio.Writer
	inTLS, authed bool
	cur           Mail
}

func (ss *session) reply(lines ...string) {
	for _, l := range lines {
		_, _ = ss.w.WriteString(l + "\r\n")
	}
	_ = ss.w.Flush()
}

func (ss *session) read() string {
	l, err := ss.r.ReadString('\n')
	if err != nil {
		return ""
	}
	return strings.TrimRight(l, "\r\n")
}

// command answers one command line; false ends the dialogue.
func (ss *session) command(line string) bool {
	s := ss.srv
	up := strings.ToUpper(line)
	switch {
	case strings.HasPrefix(up, "EHLO"):
		lines := []string{"250-fake"}
		if !ss.inTLS && !s.noTLS {
			lines = append(lines, "250-STARTTLS")
		}
		if ss.inTLS || s.noTLS {
			lines = append(lines, "250-AUTH "+s.mechs)
		}
		ss.reply(append(lines, "250 SIZE 10485760")...)
	case up == "STARTTLS":
		return ss.startTLS()
	case strings.HasPrefix(up, "AUTH PLAIN"):
		ss.authPlain(strings.TrimSpace(line[len("AUTH PLAIN"):]))
	case strings.HasPrefix(up, "AUTH LOGIN"):
		ss.authLogin()
	case strings.HasPrefix(up, "MAIL FROM:"):
		if !ss.authed {
			ss.reply("530 authentication required")
			return true
		}
		ss.cur = Mail{From: strings.Trim(line[len("MAIL FROM:"):], "<> ")}
		ss.reply("250 ok")
	case strings.HasPrefix(up, "RCPT TO:"):
		to := strings.Trim(line[len("RCPT TO:"):], "<> ")
		if rej, ok := s.rejection(to); ok {
			ss.reply(rej)
			return true
		}
		ss.cur.To = to
		ss.reply("250 ok")
	case up == "DATA":
		ss.data()
	case up == "RSET":
		ss.cur = Mail{}
		ss.reply("250 ok")
	case up == "QUIT":
		ss.reply("221 bye")
		return false
	default:
		ss.reply("502 unknown")
	}
	return true
}

func (ss *session) startTLS() bool {
	ss.reply("220 go ahead")
	tc := tls.Server(ss.conn, ss.srv.tls)
	if err := tc.Handshake(); err != nil {
		return false
	}
	ss.conn = tc
	ss.r, ss.w = bufio.NewReader(tc), bufio.NewWriter(tc)
	ss.inTLS = true
	ss.srv.mu.Lock()
	ss.srv.sawTLS = true
	ss.srv.mu.Unlock()
	return true
}

func (ss *session) authPlain(arg string) {
	if arg == "" {
		ss.reply("334 ")
		arg = ss.read()
	}
	raw, _ := base64.StdEncoding.DecodeString(arg)
	parts := strings.Split(string(raw), "\x00")
	ss.authResult(len(parts) == 3 && parts[1] == ss.srv.User && parts[2] == ss.srv.Password, "PLAIN")
}

func (ss *session) authLogin() {
	ss.reply("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
	u, _ := base64.StdEncoding.DecodeString(ss.read())
	ss.reply("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
	p, _ := base64.StdEncoding.DecodeString(ss.read())
	ss.authResult(string(u) == ss.srv.User && string(p) == ss.srv.Password, "LOGIN")
}

func (ss *session) authResult(ok bool, mech string) {
	if !ok {
		ss.reply("535 bad credentials")
		return
	}
	ss.authed = true
	ss.srv.mu.Lock()
	ss.srv.authed = append(ss.srv.authed, mech)
	ss.srv.mu.Unlock()
	ss.reply("235 ok")
}

func (ss *session) data() {
	ss.reply("354 end with .")
	var b strings.Builder
	for {
		l := ss.read()
		if l == "." {
			break
		}
		b.WriteString(strings.TrimPrefix(l, ".") + "\r\n")
	}
	ss.cur.Data = b.String()
	ss.srv.mu.Lock()
	ss.srv.mails = append(ss.srv.mails, ss.cur)
	ss.srv.mu.Unlock()
	ss.reply("250 queued")
}
