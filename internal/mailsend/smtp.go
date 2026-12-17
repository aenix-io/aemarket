package mailsend

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// Config is the SMTP relay campaign mail goes through.
type Config struct {
	Host     string
	Port     int
	User     string
	Password string
	// HeloName is the name given in EHLO; empty is "localhost".
	HeloName string
	// ImplicitTLS dials TLS from the start (port 465); otherwise the
	// connection must be upgraded by STARTTLS, and a relay that does not
	// offer it is refused.
	ImplicitTLS bool
	// TLSConfig overrides the TLS settings (tests trust their own CA).
	TLSConfig *tls.Config
	// Timeout bounds one connection's dialogue; 0 is 60 seconds.
	Timeout time.Duration
}

// The environment variables of the relay.
const (
	envSMTP         = "AEMARKET_SMTP_"
	EnvSMTPHost     = envSMTP + "HOST"
	EnvSMTPPort     = envSMTP + "PORT"
	EnvSMTPUser     = envSMTP + "USER"
	EnvSMTPPassword = envSMTP + "PASSWORD"
)

// ErrNotConfigured means no relay host is set.
var ErrNotConfigured = errors.New("no SMTP relay is configured (" + EnvSMTPHost + ")")

// ConfigFromEnv reads the relay from AEMARKET_SMTP_HOST, _PORT (587 by
// default; 465 means implicit TLS), _USER and _PASSWORD.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{Host: strings.TrimSpace(getenv(EnvSMTPHost)), Port: 587,
		User: getenv(EnvSMTPUser), Password: getenv(EnvSMTPPassword)}
	if c.Host == "" {
		return c, ErrNotConfigured
	}
	if p := strings.TrimSpace(getenv(EnvSMTPPort)); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			return c, fmt.Errorf("%s %q is not a port", EnvSMTPPort, p)
		}
		c.Port = n
	}
	c.ImplicitTLS = c.Port == 465
	if (c.User == "") != (c.Password == "") {
		return c, fmt.Errorf("set both %s and %s, or neither", EnvSMTPUser, EnvSMTPPassword)
	}
	return c, nil
}

// Addr is host:port.
func (c Config) Addr() string { return net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) }

func (c Config) tlsConfig() *tls.Config {
	if c.TLSConfig != nil {
		t := c.TLSConfig.Clone()
		if t.ServerName == "" {
			t.ServerName = c.Host
		}
		return t
	}
	return &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
}

// Result is what became of one message of a batch.
type Result struct {
	MessageID string
	Err       error
}

// SMTPError is a refusal by the relay.
type SMTPError struct {
	Code int
	Msg  string
}

func (e *SMTPError) Error() string { return fmt.Sprintf("smtp %d: %s", e.Code, e.Msg) }

// Permanent reports a 5xx refusal: retrying the same message will not help
// (an unknown recipient, a rejected sender).
func Permanent(err error) bool {
	var se *SMTPError
	return errors.As(err, &se) && se.Code >= 500
}

func wrapSMTP(err error) error {
	var te *textproto.Error
	if errors.As(err, &te) {
		return &SMTPError{Code: te.Code, Msg: te.Msg}
	}
	return err
}

// SMTPSender sends through the relay.
type SMTPSender struct {
	cfg  Config
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// NewSMTPSender makes a sender for the relay.
func NewSMTPSender(cfg Config) *SMTPSender {
	d := &net.Dialer{Timeout: 30 * time.Second}
	return &SMTPSender{cfg: cfg, dial: d.DialContext}
}

// Send sends one message and returns its Message-ID.
func (s *SMTPSender) Send(ctx context.Context, m Message) (string, error) {
	r := s.SendBatch(ctx, []Message{m})
	return r[0].MessageID, r[0].Err
}

// SendBatch sends the messages over one connection, in order. A message the
// relay refuses gets its error and the rest go on; a broken connection
// fails the remaining messages.
func (s *SMTPSender) SendBatch(ctx context.Context, msgs []Message) []Result {
	results := make([]Result, len(msgs))
	if len(msgs) == 0 {
		return results
	}
	fail := func(from int, err error) []Result {
		for i := from; i < len(msgs); i++ {
			if results[i].Err == nil && results[i].MessageID == "" {
				results[i].Err = err
			}
		}
		return results
	}
	c, conn, err := s.connect(ctx)
	if err != nil {
		return fail(0, err)
	}
	defer conn.Close()
	for i, m := range msgs {
		if err := ctx.Err(); err != nil {
			return fail(i, err)
		}
		data, id, err := Build(m)
		if err != nil {
			results[i].Err = err
			continue
		}
		if err := s.transact(c, m, data); err != nil {
			results[i].Err = err
			var se *SMTPError
			if !errors.As(err, &se) {
				return fail(i+1, fmt.Errorf("the connection to the relay broke: %w", err))
			}
			if rerr := c.Reset(); rerr != nil {
				return fail(i+1, fmt.Errorf("the relay did not accept RSET: %w", wrapSMTP(rerr)))
			}
			continue
		}
		results[i].MessageID = id
	}
	_ = c.Quit()
	return results
}

func (s *SMTPSender) transact(c *smtp.Client, m Message, data []byte) error {
	from := m.EnvelopeFrom
	if from == "" {
		from = m.From.Address
	}
	if err := c.Mail(from); err != nil {
		return wrapSMTP(err)
	}
	if err := c.Rcpt(m.To.Address); err != nil {
		return wrapSMTP(err)
	}
	w, err := c.Data()
	if err != nil {
		return wrapSMTP(err)
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	return wrapSMTP(w.Close())
}

func (s *SMTPSender) connect(ctx context.Context) (*smtp.Client, net.Conn, error) {
	cfg := s.cfg
	if cfg.Host == "" {
		return nil, nil, ErrNotConfigured
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	conn, err := s.dial(ctx, "tcp", cfg.Addr())
	if err != nil {
		return nil, nil, fmt.Errorf("dial the relay %s: %w", cfg.Addr(), err)
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	if cfg.ImplicitTLS {
		tc := tls.Client(conn, cfg.tlsConfig())
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, nil, fmt.Errorf("TLS with the relay: %w", err)
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("greeting of the relay: %w", wrapSMTP(err))
	}
	helo := cfg.HeloName
	if helo == "" {
		helo = "localhost"
	}
	if err := c.Hello(helo); err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("EHLO: %w", wrapSMTP(err))
	}
	if !cfg.ImplicitTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			_ = conn.Close()
			return nil, nil, fmt.Errorf("the relay %s does not offer STARTTLS; campaign mail is never sent in the clear", cfg.Host)
		}
		if err := c.StartTLS(cfg.tlsConfig()); err != nil {
			_ = conn.Close()
			return nil, nil, fmt.Errorf("STARTTLS: %w", wrapSMTP(err))
		}
	}
	if cfg.User != "" {
		ok, mechs := c.Extension("AUTH")
		if !ok {
			_ = conn.Close()
			return nil, nil, fmt.Errorf("the relay does not offer AUTH")
		}
		var auth smtp.Auth
		switch fields := " " + strings.ToUpper(mechs) + " "; {
		case strings.Contains(fields, " PLAIN "):
			auth = smtp.PlainAuth("", cfg.User, cfg.Password, cfg.Host)
		case strings.Contains(fields, " LOGIN "):
			auth = &loginAuth{user: cfg.User, password: cfg.Password}
		default:
			_ = conn.Close()
			return nil, nil, fmt.Errorf("the relay offers neither AUTH PLAIN nor LOGIN (%s)", mechs)
		}
		if err := c.Auth(auth); err != nil {
			_ = conn.Close()
			return nil, nil, fmt.Errorf("authentication with the relay: %w", wrapSMTP(err))
		}
	}
	return c, conn, nil
}

// loginAuth is AUTH LOGIN, which some relays offer instead of PLAIN. It is
// used only over TLS (STARTTLS is mandatory before AUTH).
type loginAuth struct {
	user, password string
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("AUTH LOGIN refused over an unencrypted connection")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(fromServer))) {
	case "username:", "user name:", "username":
		return []byte(a.user), nil
	case "password:", "password":
		return []byte(a.password), nil
	}
	return nil, fmt.Errorf("unexpected AUTH LOGIN challenge %q", fromServer)
}
