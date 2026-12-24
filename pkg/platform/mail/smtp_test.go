package mail

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

// selfSigned makes an RSA key and a self-signed certificate for 127.0.0.1.
func selfSigned(t *testing.T) (*rsa.PrivateKey, *x509.Certificate, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sns.amazonaws.com"},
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
	return key, cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// fakeSMTP is an in-process SMTP server with STARTTLS and AUTH PLAIN/LOGIN.
type fakeSMTP struct {
	t        *testing.T
	ln       net.Listener
	tls      *tls.Config
	mechs    string // "PLAIN LOGIN", "LOGIN"
	noTLS    bool   // do not offer STARTTLS
	user     string
	password string
	reject   map[string]string // recipient → reply line

	mu       sync.Mutex
	mails    []fakeMail
	authed   []string
	sawTLS   bool
	commands []string
}

type fakeMail struct {
	from, to, data string
}

func newFakeSMTP(t *testing.T) (*fakeSMTP, *x509.CertPool) {
	key, cert, _ := selfSigned(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{t: t, ln: ln, mechs: "PLAIN LOGIN", user: "AKIA", password: "secret", reject: map[string]string{},
		tls: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key}}}}
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return s, pool
}

func (s *fakeSMTP) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeSMTP) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(c)
	}
}

func (s *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r, w := bufio.NewReader(conn), bufio.NewWriter(conn)
	reply := func(lines ...string) {
		for _, l := range lines {
			_, _ = w.WriteString(l + "\r\n")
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
	var cur fakeMail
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
			if len(parts) == 3 && parts[1] == s.user && parts[2] == s.password {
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
			if string(u) == s.user && string(p) == s.password {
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
			cur = fakeMail{from: strings.Trim(line[len("MAIL FROM:"):], "<> ")}
			reply("250 ok")
		case strings.HasPrefix(up, "RCPT TO:"):
			to := strings.Trim(line[len("RCPT TO:"):], "<> ")
			if rej, ok := s.reject[to]; ok {
				reply(rej)
				continue
			}
			cur.to = to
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
			cur.data = b.String()
			s.mu.Lock()
			s.mails = append(s.mails, cur)
			s.mu.Unlock()
			reply("250 queued")
		case up == "RSET":
			cur = fakeMail{}
			reply("250 ok")
		case up == "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 unknown")
		}
	}
}

func senderFor(s *fakeSMTP, pool *x509.CertPool) *SMTPSender {
	return NewSMTPSender(Config{Host: "127.0.0.1", Port: s.port(), User: "AKIA", Password: "secret",
		TLSConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, Timeout: 5 * time.Second})
}

func TestSMTPSendBatchOverSTARTTLS(t *testing.T) {
	srv, pool := newFakeSMTP(t)
	srv.reject["gone@example.com"] = "550 5.1.1 no such user"
	srv.reject["full@example.com"] = "452 4.2.2 mailbox full"
	m1, m2, m3, m4 := testMessage(), testMessage(), testMessage(), testMessage()
	m2.To = mail.Address{Address: "gone@example.com"}
	m3.To = mail.Address{Address: "full@example.com"}
	m4.To = mail.Address{Address: "ok@example.com"}
	bad := testMessage()
	bad.Subject = ""
	res := senderFor(srv, pool).SendBatch(context.Background(), []Message{m1, m2, m3, bad, m4})
	if res[0].Err != nil || res[0].MessageID == "" || res[4].Err != nil {
		t.Fatalf("%+v", res)
	}
	if !Permanent(res[1].Err) || Permanent(res[2].Err) || res[2].Err == nil {
		t.Fatalf("5xx is permanent, 4xx is not: %v / %v", res[1].Err, res[2].Err)
	}
	if res[3].Err == nil || !strings.Contains(res[3].Err.Error(), "subject") {
		t.Fatalf("an invalid message fails alone: %v", res[3].Err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !srv.sawTLS || len(srv.authed) != 1 || srv.authed[0] != "PLAIN" {
		t.Fatalf("tls %v auth %v", srv.sawTLS, srv.authed)
	}
	if len(srv.mails) != 2 || srv.mails[0].from != "bounce@bounce.news.aenix.io" || srv.mails[0].to != "anna@example.com" || srv.mails[1].to != "ok@example.com" {
		t.Fatalf("%+v", srv.mails)
	}
	if !strings.Contains(srv.mails[0].data, "Message-ID: "+res[0].MessageID) || !strings.Contains(srv.mails[0].data, "List-Unsubscribe-Post: List-Unsubscribe=One-Click") {
		t.Fatal("the message went as built")
	}
	if !strings.Contains(strings.Join(srv.commands, " "), "RSET") {
		t.Fatal("a refused recipient resets the transaction")
	}
}

func TestSMTPAuthLogin(t *testing.T) {
	srv, pool := newFakeSMTP(t)
	srv.mechs = "LOGIN"
	if _, err := senderFor(srv, pool).Send(context.Background(), testMessage()); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.authed[0] != "LOGIN" {
		t.Fatal(srv.authed)
	}
}

func TestSMTPRefusals(t *testing.T) {
	srv, pool := newFakeSMTP(t)
	srv.noTLS = true
	if _, err := senderFor(srv, pool).Send(context.Background(), testMessage()); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("a relay without STARTTLS: %v", err)
	}
	srv2, pool2 := newFakeSMTP(t)
	s := senderFor(srv2, pool2)
	s.cfg.Password = "wrong"
	res := s.SendBatch(context.Background(), []Message{testMessage(), testMessage()})
	if res[0].Err == nil || !strings.Contains(res[0].Err.Error(), "authentication") || res[1].Err == nil {
		t.Fatalf("bad credentials fail the batch: %+v", res)
	}
	srv3, _ := newFakeSMTP(t)
	s = NewSMTPSender(Config{Host: "127.0.0.1", Port: srv3.port(), User: "AKIA", Password: "secret", Timeout: 5 * time.Second})
	if _, err := s.Send(context.Background(), testMessage()); err == nil {
		t.Fatal("an untrusted certificate is refused")
	}
	srv4, pool4 := newFakeSMTP(t)
	srv4.mechs = "CRAM-MD5"
	if _, err := senderFor(srv4, pool4).Send(context.Background(), testMessage()); err == nil || !strings.Contains(err.Error(), "neither") {
		t.Fatalf("%v", err)
	}
	if _, err := NewSMTPSender(Config{}).Send(context.Background(), testMessage()); !errors.Is(err, ErrNotConfigured) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	srv5, pool5 := newFakeSMTP(t)
	if r := senderFor(srv5, pool5).SendBatch(ctx, []Message{testMessage()}); r[0].Err == nil {
		t.Fatal("a cancelled context sends nothing")
	}
	if len(NewSMTPSender(Config{}).SendBatch(context.Background(), nil)) != 0 {
		t.Fatal("empty batch")
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := ConfigFromEnv("RELAY_", env(map[string]string{"RELAY_HOST": "email-smtp.eu-central-1.amazonaws.com", "RELAY_USER": "u", "RELAY_PASSWORD": "p"}))
	if err != nil || c.Port != 587 || c.ImplicitTLS || c.Addr() != "email-smtp.eu-central-1.amazonaws.com:587" {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = ConfigFromEnv("RELAY_", env(map[string]string{"RELAY_HOST": "h", "RELAY_PORT": "465"}))
	if err != nil || !c.ImplicitTLS {
		t.Fatalf("%+v %v", c, err)
	}
	for _, m := range []map[string]string{{}, {"RELAY_HOST": "h", "RELAY_PORT": "x"}, {"RELAY_HOST": "h", "RELAY_USER": "u"}} {
		if _, err := ConfigFromEnv("RELAY_", env(m)); err == nil {
			t.Errorf("%v accepted", m)
		}
	}
}

func TestSMTPImplicitTLS(t *testing.T) {
	key, cert, _ := selfSigned(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{cert.Raw}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &fakeSMTP{t: t, ln: ln, mechs: "PLAIN", noTLS: true, user: "AKIA", password: "secret", reject: map[string]string{}}
	go srv.serve()
	t.Cleanup(func() { ln.Close() })
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	s := senderFor(srv, pool)
	s.cfg.ImplicitTLS = true
	if _, err := s.Send(context.Background(), testMessage()); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.mails) != 1 {
		t.Fatal(srv.mails)
	}
}
