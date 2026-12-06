package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

var ErrNotConfigured = errors.New("email is not configured")

const (
	dialTimeout = 10 * time.Second
	sendTimeout = 30 * time.Second
)

type Message struct {
	To      string
	Subject string
	Text    string
}

type Sender interface {
	Send(ctx context.Context, message Message) error
}

type Config struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
}

type SMTPSender struct {
	config Config
}

type disabledSender struct{}

func New(config Config) Sender {
	if config.Host == "" || config.From == "" {
		return disabledSender{}
	}
	if config.Port == 0 {
		config.Port = 587
	}
	return &SMTPSender{config: config}
}

func (disabledSender) Send(context.Context, Message) error {
	return ErrNotConfigured
}

func (s *SMTPSender) Send(ctx context.Context, message Message) error {
	if err := validateHeaderValue(message.To); err != nil {
		return fmt.Errorf("recipient: %w", err)
	}
	if err := validateHeaderValue(message.Subject); err != nil {
		return fmt.Errorf("subject: %w", err)
	}
	address := net.JoinHostPort(s.config.Host, strconv.Itoa(s.config.Port))
	dialer := net.Dialer{Timeout: dialTimeout}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		connection.SetDeadline(deadline)
	} else {
		connection.SetDeadline(time.Now().Add(sendTimeout))
	}
	client, err := smtp.NewClient(connection, s.config.Host)
	if err != nil {
		connection.Close()
		return err
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: s.config.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if s.config.User != "" {
		if err := client.Auth(smtp.PlainAuth("", s.config.User, s.config.Password, s.config.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(s.config.From); err != nil {
		return err
	}
	if err := client.Rcpt(message.To); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(formatMessage(s.config.From, message)); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func Dispatch(sender Sender, message Message) {
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
		defer cancel()
		if err := sender.Send(ctx, message); err != nil && !errors.Is(err, ErrNotConfigured) {
			log.Printf("mailer: sending %q failed: %v", message.Subject, err)
		}
	}
	if os.Getenv("SYNC_MAILER") == "true" {
		run()
		return
	}
	go run()
}

func validateHeaderValue(value string) error {
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return errors.New("must be a single non-empty line")
	}
	return nil
}

func formatMessage(from string, message Message) []byte {
	body := strings.ReplaceAll(strings.ReplaceAll(message.Text, "\r\n", "\n"), "\n", "\r\n")
	headers := []string{
		"From: " + from,
		"To: " + message.To,
		"Subject: " + mime.QEncoding.Encode("utf-8", message.Subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
	}
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body + "\r\n")
}

type FooterSource func(ctx context.Context) string

type footerSender struct {
	inner  Sender
	footer FooterSource
}

func WithFooter(inner Sender, footer FooterSource) Sender {
	return footerSender{inner: inner, footer: footer}
}

func (s footerSender) Send(ctx context.Context, message Message) error {
	if footer := s.footer(ctx); footer != "" {
		message.Text += "\n-- \n" + footer + "\n"
	}
	return s.inner.Send(ctx, message)
}
