package ses

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // SNS's SignatureVersion 1 is SHA1 with RSA; it is checked, not chosen.
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Envelope is an Amazon SNS message as SNS delivers it to an SQS queue
// (raw message delivery off) or an HTTPS endpoint.
type Envelope struct {
	Type             string  `json:"Type"`
	MessageID        string  `json:"MessageId"`
	TopicARN         string  `json:"TopicArn"`
	Subject          *string `json:"Subject"`
	Message          string  `json:"Message"`
	Timestamp        string  `json:"Timestamp"`
	Token            string  `json:"Token"`
	SubscribeURL     string  `json:"SubscribeURL"`
	SignatureVersion string  `json:"SignatureVersion"`
	Signature        string  `json:"Signature"`
	SigningCertURL   string  `json:"SigningCertURL"`
}

// The kinds of SNS message.
const (
	typeNotification             = "Notification"
	typeSubscriptionConfirmation = "SubscriptionConfirmation"
	typeUnsubscribeConfirmation  = "UnsubscribeConfirmation"
)

// errBadSignature is returned for a message that is not provably from SNS.
var errBadSignature = errors.New("ses: the SNS message's signature does not verify")

// Verifier checks that SNS messages were signed by SNS, as AWS documents
// (Verifying the signatures of Amazon SNS messages): the signing
// certificate is fetched only over HTTPS from SNS's own host in the
// topic's region, and the signature is RSA over SHA1 (SignatureVersion 1)
// or SHA256 (SignatureVersion 2) of the message's fields in their
// documented order.
type Verifier struct {
	region string
	client *http.Client

	mu    sync.Mutex
	certs map[string]*x509.Certificate
}

// NewVerifier returns a verifier for SNS in region. client fetches the
// certificates and confirms subscriptions; nil means a client with a
// short timeout.
func NewVerifier(region string, client *http.Client) *Verifier {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	// Never follow a redirect away from SNS's host.
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Verifier{region: region, client: &c, certs: map[string]*x509.Certificate{}}
}

// snsURL parses an address SNS gave, and refuses any that is not HTTPS on
// SNS's host in the verifier's region.
func (v *Verifier) snsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != "sns."+v.region+".amazonaws.com" {
		return nil, fmt.Errorf("%w: an address is not on SNS's host", errBadSignature)
	}
	return u, nil
}

// Verify checks e's signature.
func (v *Verifier) Verify(ctx context.Context, e Envelope) error {
	var newHash func() hash.Hash
	var algo crypto.Hash
	switch e.SignatureVersion {
	case "1":
		newHash, algo = sha1.New, crypto.SHA1
	case "2":
		newHash, algo = sha256.New, crypto.SHA256
	default:
		return fmt.Errorf("%w: unknown signature version", errBadSignature)
	}
	toSign, err := stringToSign(e)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil || len(sig) == 0 {
		return fmt.Errorf("%w: the signature is not base64", errBadSignature)
	}
	u, err := v.snsURL(e.SigningCertURL)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(u.Path, ".pem") {
		return fmt.Errorf("%w: the certificate's address is not a .pem file", errBadSignature)
	}
	cert, err := v.cert(ctx, u.String())
	if err != nil {
		return err
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return fmt.Errorf("%w: the certificate's key is not RSA", errBadSignature)
	}
	h := newHash()
	h.Write([]byte(toSign))
	if err := rsa.VerifyPKCS1v15(key, algo, h.Sum(nil), sig); err != nil {
		return errBadSignature
	}
	return nil
}

// stringToSign is each signed field's name and value, each on its own
// line, in the order AWS documents for the message's type.
func stringToSign(e Envelope) (string, error) {
	var b strings.Builder
	add := func(name, value string) {
		b.WriteString(name + "\n" + value + "\n")
	}
	switch e.Type {
	case typeNotification:
		add("Message", e.Message)
		add("MessageId", e.MessageID)
		if e.Subject != nil {
			add("Subject", *e.Subject)
		}
		add("Timestamp", e.Timestamp)
		add("TopicArn", e.TopicARN)
		add("Type", e.Type)
	case typeSubscriptionConfirmation, typeUnsubscribeConfirmation:
		add("Message", e.Message)
		add("MessageId", e.MessageID)
		add("SubscribeURL", e.SubscribeURL)
		add("Timestamp", e.Timestamp)
		add("Token", e.Token)
		add("TopicArn", e.TopicARN)
		add("Type", e.Type)
	default:
		return "", fmt.Errorf("%w: unknown message type", errBadSignature)
	}
	return b.String(), nil
}

// maxCertSize bounds a certificate download.
const maxCertSize = 64 << 10

// cert returns the certificate at u, fetched once and kept while valid.
func (v *Verifier) cert(ctx context.Context, u string) (*x509.Certificate, error) {
	now := time.Now()
	v.mu.Lock()
	c, ok := v.certs[u]
	v.mu.Unlock()
	if ok && now.Before(c.NotAfter) && now.After(c.NotBefore) {
		return c, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ses: fetching SNS's signing certificate: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ses: fetching SNS's signing certificate: status %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxCertSize))
	if err != nil {
		return nil, fmt.Errorf("ses: fetching SNS's signing certificate: %w", err)
	}
	block, _ := pem.Decode(body)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("%w: the certificate is not PEM", errBadSignature)
	}
	c, err = x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: the certificate does not parse", errBadSignature)
	}
	if now.Before(c.NotBefore) || now.After(c.NotAfter) {
		return nil, fmt.Errorf("%w: the certificate has expired or is not yet valid", errBadSignature)
	}
	v.mu.Lock()
	v.certs[u] = c
	v.mu.Unlock()
	return c, nil
}

// confirm follows a verified SubscriptionConfirmation's SubscribeURL,
// which subscribes the queue to the topic.
func (v *Verifier) confirm(ctx context.Context, e Envelope) error {
	u, err := v.snsURL(e.SubscribeURL)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	res, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("ses: confirming the SNS subscription: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxCertSize))
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("ses: confirming the SNS subscription: status %d", res.StatusCode)
	}
	return nil
}

// Confirm follows a verified SubscriptionConfirmation's SubscribeURL, for
// other intakes that read SNS through SQS (package mailin).
func (v *Verifier) Confirm(ctx context.Context, e Envelope) error {
	return v.confirm(ctx, e)
}

// SigningString is the text SNS signs for e, for tests elsewhere that
// sign messages as SNS does (package sestest).
func SigningString(e Envelope) (string, error) {
	return stringToSign(e)
}
