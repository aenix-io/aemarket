package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
)

// UnsuitableError is a relay that lacks what every letter needs.
type UnsuitableError struct{ What string }

func (e *UnsuitableError) Error() string { return e.What }

// Reason says why a letter did not go, for a log that must name nobody. A
// relay is free to repeat the address, or the letter, in its answer, so of
// an answer only the code is given; an error of an unknown kind gives
// nothing of its own.
func Reason(err error) string {
	var answer *SMTPError
	var unsuitable *UnsuitableError
	var certificate *tls.CertificateVerificationError
	var connection *net.OpError
	var name *net.DNSError
	switch {
	case errors.As(err, &answer):
		return fmt.Sprintf("the relay answered %d", answer.Code)
	case errors.As(err, &unsuitable):
		return unsuitable.What
	case errors.As(err, &certificate):
		return certificate.Error()
	case errors.Is(err, context.Canceled):
		return "the program is closing"
	case errors.As(err, &name):
		return name.Error()
	case errors.As(err, &connection):
		return connection.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return "the relay took too long"
	case errors.Is(err, ErrNotConfigured):
		return ErrNotConfigured.Error()
	}
	return "the relay did not take it, and its answer was not one of SMTP"
}
