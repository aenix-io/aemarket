package mailsend

// StringToSign is the canonical string SNS signs for the envelope; a test
// relay signs its notifications with it.
func (e SNSEnvelope) StringToSign() (string, error) { return e.stringToSign() }
