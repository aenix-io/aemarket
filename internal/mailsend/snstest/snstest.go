// Package snstest signs Amazon SNS envelopes the way SNS does, with a
// self-signed certificate a mailsend.SNSVerifier is given through its
// fetcher: for tests of the bounce and complaint webhook.
package snstest

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/mailsend"
)

// CertURL is where the test certificate claims to live.
const CertURL = "https://sns.eu-central-1.amazonaws.com/SimpleNotificationService-test.pem"

// Signer signs envelopes.
type Signer struct {
	key     *rsa.PrivateKey
	certPEM []byte
}

// New makes a key and a certificate.
func New(t testing.TB) *Signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sns.amazonaws.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &Signer{key: key, certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// Verifier accepts the signer's envelopes on the topics.
func (s *Signer) Verifier(topics ...string) *mailsend.SNSVerifier {
	return &mailsend.SNSVerifier{TopicARNs: topics, Fetch: func(context.Context, string) ([]byte, error) { return s.certPEM, nil }}
}

// Sign signs an envelope (signature version 2) and returns its JSON.
func (s *Signer) Sign(t testing.TB, e mailsend.SNSEnvelope) []byte {
	t.Helper()
	e.SignatureVersion, e.SigningCertURL = "2", CertURL
	str, err := e.StringToSign()
	if err != nil {
		t.Fatal(err)
	}
	d := sha256.Sum256([]byte(str))
	sig, err := rsa.SignPKCS1v15(nil, s.key, crypto.SHA256, d[:])
	if err != nil {
		t.Fatal(err)
	}
	e.Signature = base64.StdEncoding.EncodeToString(sig)
	b, _ := json.Marshal(e)
	return b
}
