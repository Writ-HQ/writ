// Package sestest signs SNS messages as SNS does, with a key made for the
// test, and answers the verifier's requests in place of SNS's host, so
// intakes that read SNS through SQS can be tested without the network.
package sestest

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/messaging/ses"
)

// CertURL is where the fake's certificate is served.
const CertURL = "https://sns.ca-central-1.amazonaws.com/SimpleNotificationService-example.pem"

// SNS is the fake.
type SNS struct {
	key     *rsa.PrivateKey
	certPEM []byte
}

// New makes a fake with a fresh key.
func New(t testing.TB) *SNS {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sns.ca-central-1.amazonaws.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &SNS{key: key, certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// RoundTrip serves the certificate, and answers anything else as a
// confirmed subscription.
func (f *SNS) RoundTrip(r *http.Request) (*http.Response, error) {
	body := []byte("<ConfirmSubscriptionResponse/>")
	if r.URL.String() == CertURL {
		body = f.certPEM
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

// Verifier is a verifier that trusts the fake.
func (f *SNS) Verifier() *ses.Verifier {
	return ses.NewVerifier("ca-central-1", &http.Client{Transport: f})
}

// Sign signs e with SignatureVersion 2.
func (f *SNS) Sign(t testing.TB, e ses.Envelope) ses.Envelope {
	t.Helper()
	e.SignatureVersion, e.SigningCertURL = "2", CertURL
	s, err := ses.SigningString(e)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(s))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	e.Signature = base64.StdEncoding.EncodeToString(sig)
	return e
}
