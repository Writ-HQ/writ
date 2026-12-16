package mailboxes

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// This file is a stand-in SMTP server for the tests: just enough of the
// protocol (EHLO, STARTTLS, AUTH PLAIN and LOGIN, MAIL, RCPT, DATA, QUIT)
// to be sent through, with switches for each way a real one can fail.

const testHost = "mail.example.test"

// standIn is a mail server on 127.0.0.1.
type standIn struct {
	t        *testing.T
	ln       net.Listener
	cert     tls.Certificate
	implicit bool // TLS from the start (port 465) rather than STARTTLS

	// What the server does.
	noStartTLS     bool   // does not offer STARTTLS
	mechanisms     string // AUTH mechanisms offered; "" is "PLAIN LOGIN"
	username       string
	password       string
	refuseSender   bool
	refuseRcpt     bool
	hang           bool // answers nothing after connecting
	temporaryLogin bool // answers 454 to signing in

	mu       sync.Mutex
	messages []received
}

type received struct {
	from, to string
	data     string
}

// testCert is a certificate for testHost and the pool that trusts it.
func testCert(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// startStandIn starts a server with a certificate for testHost and
// returns it with a Dialer that trusts it and dials it for any host.
func startStandIn(t *testing.T, implicit bool, configure func(*standIn)) (*standIn, Dialer) {
	t.Helper()
	cert, pool := testCert(t, testHost)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &standIn{t: t, ln: ln, cert: cert, implicit: implicit, username: "pat@example.test", password: "app-password-1"}
	if configure != nil {
		configure(s)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go s.serve()
	addr := ln.Addr().String()
	return s, Dialer{AllowPrivate: true, RootCAs: pool, Timeout: 3 * time.Second, address: func(string, int) string { return addr }}
}

func (s *standIn) received() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]received(nil), s.messages...)
}

func (s *standIn) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

// set changes what the server does, for connections from now on.
func (s *standIn) set(change func(*standIn)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
}

// config returns what the server does now.
func (s *standIn) config() standInConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return standInConfig{
		noStartTLS: s.noStartTLS, mechanisms: s.mechanisms, username: s.username, password: s.password,
		refuseSender: s.refuseSender, refuseRcpt: s.refuseRcpt, hang: s.hang, temporaryLogin: s.temporaryLogin,
	}
}

type standInConfig struct {
	noStartTLS, refuseSender, refuseRcpt, hang, temporaryLogin bool
	mechanisms, username, password                             string
}

func (s *standIn) handle(conn net.Conn) {
	c := s.config()
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if c.hang {
		time.Sleep(5 * time.Second)
		return
	}
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12}
	encrypted := false
	if s.implicit {
		conn = tls.Server(conn, tlsCfg)
		encrypted = true
	}
	r := bufio.NewReader(conn)
	say := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	say("220 " + testHost + " ready")
	var msg received
	signedIn := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch verb {
		case "EHLO", "HELO":
			lines := []string{"250-" + testHost}
			if !encrypted && !c.noStartTLS && !s.implicit {
				lines = append(lines, "250-STARTTLS")
			}
			mech := c.mechanisms
			if mech == "" {
				mech = "PLAIN LOGIN"
			}
			lines = append(lines, "250-AUTH "+mech, "250 8BITMIME")
			for _, l := range lines {
				say(l)
			}
		case "STARTTLS":
			say("220 go ahead")
			tc := tls.Server(conn, tlsCfg)
			if err := tc.HandshakeContext(context.Background()); err != nil {
				return
			}
			conn, r, encrypted = tc, bufio.NewReader(tc), true
		case "AUTH":
			fields := strings.Fields(line)
			var user, pass string
			switch strings.ToUpper(fields[1]) {
			case "PLAIN":
				var b64 string
				if len(fields) > 2 {
					b64 = fields[2]
				} else {
					say("334 ")
					b64, _ = r.ReadString('\n')
				}
				raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
				parts := strings.Split(string(raw), "\x00")
				if len(parts) == 3 {
					user, pass = parts[1], parts[2]
				}
			case "LOGIN":
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, _ := r.ReadString('\n')
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				p, _ := r.ReadString('\n')
				ub, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(u))
				pb, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(p))
				user, pass = string(ub), string(pb)
			default:
				say("504 unknown mechanism")
				continue
			}
			switch {
			case c.temporaryLogin:
				say("454 4.7.0 try again later")
			case user == c.username && pass == c.password:
				signedIn = true
				say("235 2.7.0 accepted")
			default:
				say("535 5.7.8 credentials invalid")
			}
		case "MAIL":
			if !signedIn {
				say("530 5.7.0 sign in first")
				continue
			}
			if c.refuseSender {
				say("553 5.7.1 not your address")
				continue
			}
			msg = received{from: between(line)}
			say("250 ok")
		case "RCPT":
			if c.refuseRcpt {
				say("550 5.1.1 no such user")
				continue
			}
			msg.to = between(line)
			say("250 ok")
		case "DATA":
			say("354 go ahead")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			msg.data = b.String()
			s.mu.Lock()
			s.messages = append(s.messages, msg)
			s.mu.Unlock()
			say("250 queued")
		case "RSET", "NOOP":
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("502 not implemented")
		}
	}
}

// between returns what is between < and > in an SMTP command.
func between(line string) string {
	start, end := strings.Index(line, "<"), strings.Index(line, ">")
	if start < 0 || end < start {
		return ""
	}
	return line[start+1 : end]
}
