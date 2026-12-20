package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestSMTPDelivery(t *testing.T) {
	for _, test := range []struct {
		name, reply string
	}{
		{"accepted", "250 queued"},
		{"rejected", "550 secret response with token"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := make(chan []byte, 1)
			m := testSMTP(t, func(c *textproto.Conn) {
				defer close(data)
				c.PrintfLine("220 ready")
				auth := base64.StdEncoding.EncodeToString([]byte("\x00user\x00password"))
				for _, step := range []struct{ want, reply string }{
					{"EHLO localhost", "250-test\r\n250 AUTH PLAIN"},
					{"AUTH PLAIN " + auth, "235 OK"},
					{"MAIL FROM:<sender@example.test>", "250 OK"},
					{"RCPT TO:<student@example.test>", "250 OK"},
					{"DATA", "354 send message"},
				} {
					line, err := c.ReadLine()
					if err != nil || line != step.want {
						t.Errorf("unexpected command at %s: %v", strings.Fields(step.want)[0], err)
						return
					}
					c.PrintfLine("%s", step.reply)
				}
				raw, err := c.ReadDotBytes()
				if err != nil {
					t.Error(err)
					return
				}
				data <- raw
				c.PrintfLine("%s", test.reply)
				// Disconnect without QUIT. The final DATA reply decides the result.
			})
			err := m.Send(t.Context(), "student@example.test", "Код", "<b>1234</b>", "Код 1234")
			if test.name == "rejected" {
				if err == nil || strings.Contains(err.Error(), "secret") {
					t.Fatalf("unsafe or missing error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			msg, err := mail.ReadMessage(bytes.NewReader(<-data))
			if err != nil {
				t.Fatal(err)
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
			if err != nil || subject != "Код" || msg.Header.Get("To") != "<student@example.test>" ||
				msg.Header.Get("From") != "<sender@example.test>" {
				t.Fatalf("unexpected headers: %v", msg.Header)
			}
			kind, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
			if err != nil || kind != "multipart/alternative" {
				t.Fatalf("unexpected MIME type: %s (%v)", kind, err)
			}
			reader := multipart.NewReader(msg.Body, params["boundary"])
			for _, want := range []string{"Код 1234", "<b>1234</b>"} {
				part, err := reader.NextPart()
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(part)
				if err != nil || strings.TrimSpace(string(body)) != want {
					t.Fatalf("unexpected message body: %q, %v", body, err)
				}
			}
		})
	}
}

func TestSMTPTimeout(t *testing.T) {
	m := testSMTP(t, func(c *textproto.Conn) {
		// Withhold the greeting until the client abandons the connection.
		c.ReadLine()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := m.Send(ctx, "teacher@example.test", "code", "", "1234")
	if err == nil || ctx.Err() == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("SMTP did not respect request timeout: %v", err)
	}
}

func TestSMTPUntrustedServer(t *testing.T) {
	m := testSMTP(t, func(c *textproto.Conn) {
		if _, err := c.ReadLine(); err == nil {
			t.Error("client sent data to untrusted server")
		}
	})
	m.dialer.Config.RootCAs = x509.NewCertPool()
	if err := m.Send(t.Context(), "teacher@example.test", "code", "", "1234"); err == nil {
		t.Fatal("untrusted certificate accepted")
	}
}

func testSMTP(t *testing.T, serve func(*textproto.Conn)) *SMTPMailer {
	t.Helper()
	// Reuse the standard library's loopback certificate for the SMTP listener.
	cert := httptest.NewTLSServer(nil)
	cert.Close()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", cert.TLS.Clone())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		listener.Close()
		<-done
	})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		serve(textproto.NewConn(conn))
	}()
	m, err := NewSMTPMailer("127.0.0.1", "sender@example.test", "user", "password")
	if err != nil {
		t.Fatal(err)
	}
	m.addr = listener.Addr().String()
	m.dialer.Config.RootCAs = x509.NewCertPool()
	m.dialer.Config.RootCAs.AddCert(cert.Certificate())
	return m
}
