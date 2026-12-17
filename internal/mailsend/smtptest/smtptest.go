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
	r, w := bufio.NewReader(conn), bufio.NewWriter(conn)
	reply := func(lines ...string) {
		for _, l := range lines {
			w.WriteString(l + "\r\n")
		}
		w.Flush()
	}
	read := func() string {
		l, err := r.ReadString('\n')
		if err != nil {
			return ""
		}
		return strings.TrimRight(l, "\r\n")
	}
	reply("220 fake ESMTP")
	inTLS, authed := false, false
	var cur Mail
	for {
		line := read()
		if line == "" {
			return
		}
		s.mu.Lock()
		s.commands = append(s.commands, strings.SplitN(line, " ", 2)[0])
		s.mu.Unlock()
		up := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(up, "EHLO"):
			lines := []string{"250-fake"}
			if !inTLS && !s.noTLS {
				lines = append(lines, "250-STARTTLS")
			}
			if inTLS || s.noTLS {
				lines = append(lines, "250-AUTH "+s.mechs)
			}
			reply(append(lines, "250 SIZE 10485760")...)
		case up == "STARTTLS":
			reply("220 go ahead")
			tc := tls.Server(conn, s.tls)
			if err := tc.Handshake(); err != nil {
				return
			}
			conn = tc
			r, w = bufio.NewReader(tc), bufio.NewWriter(tc)
			inTLS = true
			s.mu.Lock()
			s.sawTLS = true
			s.mu.Unlock()
		case strings.HasPrefix(up, "AUTH PLAIN"):
			arg := strings.TrimSpace(line[len("AUTH PLAIN"):])
			if arg == "" {
				reply("334 ")
				arg = read()
			}
			raw, _ := base64.StdEncoding.DecodeString(arg)
			parts := strings.Split(string(raw), "\x00")
			if len(parts) == 3 && parts[1] == s.User && parts[2] == s.Password {
				authed = true
				s.mu.Lock()
				s.authed = append(s.authed, "PLAIN")
				s.mu.Unlock()
				reply("235 ok")
			} else {
				reply("535 bad credentials")
			}
		case strings.HasPrefix(up, "AUTH LOGIN"):
			reply("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
			u, _ := base64.StdEncoding.DecodeString(read())
			reply("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
			p, _ := base64.StdEncoding.DecodeString(read())
			if string(u) == s.User && string(p) == s.Password {
				authed = true
				s.mu.Lock()
				s.authed = append(s.authed, "LOGIN")
				s.mu.Unlock()
				reply("235 ok")
			} else {
				reply("535 bad credentials")
			}
		case strings.HasPrefix(up, "MAIL FROM:"):
			if !authed {
				reply("530 authentication required")
				continue
			}
			cur = Mail{From: strings.Trim(line[len("MAIL FROM:"):], "<> ")}
			reply("250 ok")
		case strings.HasPrefix(up, "RCPT TO:"):
			to := strings.Trim(line[len("RCPT TO:"):], "<> ")
			if rej, ok := s.rejection(to); ok {
				reply(rej)
				continue
			}
			cur.To = to
			reply("250 ok")
		case up == "DATA":
			reply("354 end with .")
			var b strings.Builder
			for {
				l := read()
				if l == "." {
					break
				}
				b.WriteString(strings.TrimPrefix(l, ".") + "\r\n")
			}
			cur.Data = b.String()
			s.mu.Lock()
			s.mails = append(s.mails, cur)
			s.mu.Unlock()
			reply("250 queued")
		case up == "RSET":
			cur = Mail{}
			reply("250 ok")
		case up == "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 unknown")
		}
	}
}
