package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
)

type SMTPMailer struct {
	addr   string
	from   string
	auth   smtp.Auth
	dialer tls.Dialer
}

func NewSMTPMailer(host, from, username, password string) (*SMTPMailer, error) {
	if host == "" || strings.ContainsAny(host, " \t\r\n/:@") {
		return nil, errors.New("SMTP_HOST must be a hostname")
	}
	if !validAddress(from) {
		return nil, errors.New("MAIL_FROM must be a single email address")
	}
	if username == "" || password == "" {
		return nil, errors.New("SMTP credentials are required")
	}
	return &SMTPMailer{
		addr:   net.JoinHostPort(host, "465"),
		from:   from,
		auth:   smtp.PlainAuth("", username, password, host),
		dialer: tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}},
	}, nil
}

func validAddress(value string) bool {
	addr, err := mail.ParseAddress(value)
	return err == nil && addr.Address == value && !strings.ContainsAny(value, "\r\n")
}

func (m *SMTPMailer) Send(ctx context.Context, recipient, subject, html, text string) error {
	msg := gomail.NewMsg()
	if !validAddress(recipient) || msg.To(recipient) != nil || msg.From(m.from) != nil {
		return errors.New("invalid email address")
	}
	msg.Subject(subject)
	msg.SetBodyString(gomail.TypeTextPlain, text)
	if html != "" {
		msg.AddAlternativeString(gomail.TypeTextHTML, html)
	}

	// Bound the entire exchange, including the wait for acceptance after DATA.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := m.dialer.DialContext(ctx, "tcp", m.addr)
	if err != nil {
		return errors.New("SMTP connection failed")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	// The auth service logs errors. Never propagate server replies or message data.
	client, err := smtp.NewClient(conn, m.dialer.Config.ServerName)
	if err != nil || client.Auth(m.auth) != nil {
		return errors.New("SMTP handshake or authentication failed")
	}
	if client.Mail(m.from) != nil || client.Rcpt(recipient) != nil {
		return errors.New("SMTP address rejected")
	}
	body, err := client.Data()
	if err != nil {
		return errors.New("SMTP message rejected")
	}
	if _, err := msg.WriteTo(body); err != nil {
		return errors.New("SMTP message write failed")
	}
	if err := body.Close(); err != nil {
		return errors.New("SMTP acceptance unconfirmed")
	}
	// The server has accepted the message even if it disconnects during QUIT.
	_ = client.Quit()
	return nil
}
