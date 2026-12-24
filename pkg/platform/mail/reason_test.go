package mail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
)

// TestReason: whatever a relay writes, the reason has no word of it.
func TestReason(t *testing.T) {
	const guest = "anna@acme.example"
	for want, err := range map[string]error{
		"answered 550":     &SMTPError{Code: 550, Msg: "5.1.1 <" + guest + "> unknown"},
		"took too long":    context.DeadlineExceeded,
		"is closing":       context.Canceled,
		"not one of SMTP":  errors.New("short response: " + guest),
		"STARTTLS":         &UnsuitableError{"the relay x does not offer STARTTLS"},
		"refused":          &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")},
		"no such host":     &net.DNSError{Err: "no such host", Name: "mail.example"},
		"no SMTP relay is": ErrNotConfigured,
	} {
		got := Reason(fmt.Errorf("the connection to the relay broke: %w", err))
		if !strings.Contains(got, want) || strings.Contains(got, guest) {
			t.Errorf("%v: %q", err, got)
		}
	}
}
