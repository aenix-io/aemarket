package mailsend

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func TestPersonalize(t *testing.T) {
	h, txt := Personalize(`<a href="`+sales.UnsubscribePlaceholder+`">Leave</a>`, "Leave: "+sales.UnsubscribePlaceholder, "https://news.example.com/u?t=abc&x=1")
	if h != `<a href="https://news.example.com/u?t=abc&amp;x=1">Leave</a>` || txt != "Leave: https://news.example.com/u?t=abc&x=1" {
		t.Fatalf("%s\n%s", h, txt)
	}
}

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
