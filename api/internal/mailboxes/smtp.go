package mailboxes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

// This file is the SMTP client that sends from a person's own mailbox
// (decision 0086). It only ever connects to a server on the internet, on
// port 465 (TLS from the start) or 587 (STARTTLS, which the server must
// offer), with the server's certificate checked against its name, and
// signs in before sending. It is Go's net/smtp, with a dialer that
// refuses addresses that are not public, checked on the address actually
// dialled, as webhooks are (decision 0059).

// Ports a mailbox may use.
const (
	PortTLS      = 465
	PortStartTLS = 587
)

// SendTimeout is the longest one connection, from dialling to the end of
// the message, may take.
const SendTimeout = 30 * time.Second

// Step names what went wrong talking to a mail server. The API returns it
// as the error code of a connection test.
type Step string

// The steps a send can fail at.
const (
	StepConnection Step = "connection_failed"
	StepTLS        Step = "tls_required"
	StepSignIn     Step = "sign_in_refused"
	StepSender     Step = "sender_refused"
	StepTimeout    Step = "timeout"
	StepAddress    Step = "address_not_allowed"
	// StepRecipient is the server refusing the address the message is to.
	// A connection test is to the mailbox's own address, so the API
	// reports it as StepSender.
	StepRecipient Step = "recipient_refused"
)

// SendError is a message that did not go, and why. Its text names the
// step only: never the server, the address or what the server said.
type SendError struct {
	Step Step
	err  error
}

func (e *SendError) Error() string { return "mailboxes: sending failed: " + string(e.Step) }

// Unwrap returns the underlying error, for errors.Is; it may hold what the
// server said, so it is never logged.
func (e *SendError) Unwrap() error { return e.err }

// Server is where a mailbox sends from and how it signs in.
type Server struct {
	Host     string
	Port     int
	Username string
	Password string
}

// Dialer sends messages through mail servers.
type Dialer struct {
	// AllowPrivate lets it connect to addresses on private networks, for
	// local development only. Encryption and the certificate are checked
	// all the same.
	AllowPrivate bool
	// RootCAs are the certificates trusted; nil is the system's.
	RootCAs *x509.CertPool
	// Timeout is the longest a send may take; 0 is SendTimeout.
	Timeout time.Duration
	// address returns where to dial for a host and port. Tests point it
	// at their own server; nil dials the host and port.
	address func(host string, port int) string
}

var errNotAllowed = errors.New("mailboxes: the address is not on the internet")

// Send delivers msg, a whole message with its headers, from from to to,
// through srv. It returns a *SendError for every failure.
func (d Dialer) Send(ctx context.Context, srv Server, from, to string, msg []byte) error {
	if srv.Port != PortTLS && srv.Port != PortStartTLS {
		return &SendError{Step: StepConnection, err: errors.New("mailboxes: only ports 465 and 587")}
	}
	if err := allowedHost(srv.Host, d.AllowPrivate); err != nil {
		return &SendError{Step: StepAddress, err: err}
	}
	timeout := d.Timeout
	if timeout == 0 {
		timeout = SendTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addr := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
	if d.address != nil {
		addr = d.address(srv.Host, srv.Port)
	}
	conn, err := d.netDialer().DialContext(ctx, "tcp", addr)
	if err != nil {
		return classify(ctx, StepConnection, err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// Stop waiting on the connection as soon as ctx ends.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	cfg := &tls.Config{ServerName: srv.Host, RootCAs: d.RootCAs, MinVersion: tls.VersionTLS12}
	if srv.Port == PortTLS {
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			return classify(ctx, StepTLS, err)
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, srv.Host)
	if err != nil {
		return classify(ctx, StepConnection, err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Hello("localhost"); err != nil {
		return classify(ctx, StepConnection, err)
	}
	if srv.Port == PortStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &SendError{Step: StepTLS, err: errors.New("mailboxes: the server does not offer STARTTLS")}
		}
		if err := c.StartTLS(cfg); err != nil {
			return classify(ctx, StepTLS, err)
		}
	}
	ok, mechanisms := c.Extension("AUTH")
	if !ok {
		return &SendError{Step: StepSignIn, err: errors.New("mailboxes: the server offers no way to sign in")}
	}
	if err := c.Auth(chooseAuth(mechanisms, srv)); err != nil {
		return classify(ctx, StepSignIn, err)
	}
	if err := c.Mail(from); err != nil {
		return classify(ctx, StepSender, err)
	}
	if err := c.Rcpt(to); err != nil {
		return classify(ctx, StepRecipient, err)
	}
	w, err := c.Data()
	if err != nil {
		return classify(ctx, StepSender, err)
	}
	if _, err := w.Write(msg); err != nil {
		return classify(ctx, StepConnection, err)
	}
	// The server has the message once it answers the end of DATA; what
	// happens after that (QUIT) does not change whether it went.
	if err := w.Close(); err != nil {
		return classify(ctx, StepSender, err)
	}
	_ = c.Quit()
	return nil
}

func (d Dialer) netDialer() *net.Dialer {
	nd := &net.Dialer{}
	if d.AllowPrivate {
		return nd
	}
	nd.Control = func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !webhooks.Public(ap.Addr()) {
			return errNotAllowed
		}
		return nil
	}
	return nd
}

// allowedHost refuses names that are not on the internet: localhost, and
// .internal and .local names, and addresses that are not public. Names
// are checked again on the address dialled.
func allowedHost(host string, allowPrivate bool) error {
	if allowPrivate {
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local") {
		return errNotAllowed
	}
	if ip, err := netip.ParseAddr(host); err == nil && !webhooks.Public(ip) {
		return errNotAllowed
	}
	return nil
}

// classify turns an error at step into a SendError: a timeout, an address
// that is not allowed, a certificate that does not check out, or what the
// server answered (a 5xx at a step is that step refused; a 4xx is a
// temporary failure).
func classify(ctx context.Context, step Step, err error) *SendError {
	var (
		netErr  net.Error
		proto   *textproto.Error
		certErr *tls.CertificateVerificationError
		hostErr x509.HostnameError
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
	)
	switch {
	case errors.Is(err, errNotAllowed):
		return &SendError{Step: StepAddress, err: err}
	case errors.As(err, &certErr), errors.As(err, &hostErr), errors.As(err, &unknown), errors.As(err, &invalid):
		return &SendError{Step: StepTLS, err: err}
	case errors.Is(err, context.DeadlineExceeded), ctx.Err() != nil, errors.As(err, &netErr) && netErr.Timeout():
		return &SendError{Step: StepTimeout, err: err}
	case errors.As(err, &proto):
		if proto.Code >= 500 {
			return &SendError{Step: step, err: err}
		}
		// 4xx, such as 454 to signing in: try again later.
		return &SendError{Step: StepConnection, err: err}
	case step == StepSignIn:
		// net/smtp's own refusals (no encryption, a mechanism it cannot
		// do) are about the server, not the password.
		return &SendError{Step: StepTLS, err: err}
	case step == StepTLS:
		return &SendError{Step: StepTLS, err: err}
	default:
		return &SendError{Step: StepConnection, err: err}
	}
}

// chooseAuth signs in with PLAIN where the server offers it, and LOGIN
// otherwise (Microsoft 365 offers only LOGIN and XOAUTH2).
func chooseAuth(mechanisms string, srv Server) smtp.Auth {
	for _, m := range strings.Fields(strings.ToUpper(mechanisms)) {
		if m == "PLAIN" {
			return smtp.PlainAuth("", srv.Username, srv.Password, srv.Host)
		}
	}
	return loginAuth{username: srv.Username, password: srv.Password, host: srv.Host}
}

// loginAuth is the LOGIN mechanism: the server asks for the user name and
// then the password. Like smtp.PlainAuth, it refuses to send them over a
// connection that is not encrypted.
type loginAuth struct {
	username, password, host string
}

func (a loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("mailboxes: refusing to sign in without encryption")
	}
	if server.Name != a.host {
		return "", nil, errors.New("mailboxes: wrong host name")
	}
	return "LOGIN", nil, nil
}

func (a loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	prompt := strings.ToLower(strings.TrimSpace(string(fromServer)))
	switch {
	case strings.HasPrefix(prompt, "user"):
		return []byte(a.username), nil
	case strings.HasPrefix(prompt, "pass"):
		return []byte(a.password), nil
	default:
		return nil, errors.New("mailboxes: the server asked for something other than a user name or password")
	}
}
