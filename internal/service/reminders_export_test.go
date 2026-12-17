package service

import "time"

// MailMomentForTest is mailMoment for the external tests.
func MailMomentForTest(s *Service, t time.Time) string { return s.mailMoment(t) }
