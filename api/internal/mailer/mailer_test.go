package mailer

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type capturedMail struct {
	from, to string
	data     string
	auth     string
}

type fakeSMTP struct {
	listener  net.Listener
	mu        sync.Mutex
	mails     []capturedMail
	rejectTo  atomic.Bool
	stall     atomic.Bool
	port      int
	host      string
	connected chan struct{}
}

func startSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeSMTP{listener: listener, host: "127.0.0.1", connected: make(chan struct{}, 8)}
	server.port = listener.Addr().(*net.TCPAddr).Port
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go server.serve(connection)
		}
	}()
	return server
}

func (s *fakeSMTP) serve(connection net.Conn) {
	defer connection.Close()
	s.connected <- struct{}{}
	if s.stall.Load() {
		time.Sleep(5 * time.Second)
		return
	}
	reader := bufio.NewReader(connection)
	write := func(line string) { connection.Write([]byte(line + "\r\n")) }
	write("220 fake ready")
	var mail capturedMail
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "EHLO"):
			connection.Write([]byte("250-fake\r\n250 AUTH PLAIN\r\n"))
		case strings.HasPrefix(line, "AUTH PLAIN"):
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, "AUTH PLAIN "))
			mail.auth = strings.ReplaceAll(string(raw), "\x00", "|")
			write("235 ok")
		case strings.HasPrefix(line, "MAIL FROM:"):
			mail.from = strings.Trim(strings.TrimPrefix(line, "MAIL FROM:"), "<>")
			write("250 ok")
		case strings.HasPrefix(line, "RCPT TO:"):
			if s.rejectTo.Load() {
				write("550 no such user")
				continue
			}
			mail.to = strings.Trim(strings.TrimPrefix(line, "RCPT TO:"), "<>")
			write("250 ok")
		case line == "DATA":
			write("354 go ahead")
			var data strings.Builder
			for {
				part, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if part == ".\r\n" {
					break
				}
				data.WriteString(part)
			}
			mail.data = data.String()
			s.mu.Lock()
			s.mails = append(s.mails, mail)
			s.mu.Unlock()
			write("250 queued")
		case line == "QUIT":
			write("221 bye")
			return
		default:
			write("250 ok")
		}
	}
}

func (s *fakeSMTP) sent() []capturedMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]capturedMail(nil), s.mails...)
}

func newSender(server *fakeSMTP, user, password string) Sender {
	return New(Config{Host: server.host, Port: server.port, User: user, Password: password, From: "Rent Car <noreply@rent.test>"})
}

func TestSMTPSenderDeliversTheMessage(t *testing.T) {
	server := startSMTP(t)
	err := newSender(server, "", "").Send(context.Background(), Message{
		To: "budi@example.com", Subject: "Reset your password", Text: "Line one\n.dot at the start\nLast line",
	})
	if err != nil {
		t.Fatal(err)
	}
	mails := server.sent()
	if len(mails) != 1 {
		t.Fatalf("got %d mails", len(mails))
	}
	mail := mails[0]
	if mail.to != "budi@example.com" {
		t.Errorf("rcpt %q", mail.to)
	}
	for _, want := range []string{
		"From: Rent Car <noreply@rent.test>", "To: budi@example.com", "Subject: Reset your password",
		"Content-Type: text/plain; charset=UTF-8", "MIME-Version: 1.0", "\r\n\r\nLine one\r\n",
	} {
		if !strings.Contains(mail.data, want) {
			t.Errorf("message is missing %q:\n%s", want, mail.data)
		}
	}
	if !strings.Contains(mail.data, "\r\n.dot at the start\r\n") && !strings.Contains(mail.data, "\r\n..dot at the start\r\n") {
		t.Errorf("a leading dot must survive transport:\n%s", mail.data)
	}
}

func TestSMTPSenderEncodesNonASCIISubjects(t *testing.T) {
	server := startSMTP(t)
	if err := newSender(server, "", "").Send(context.Background(), Message{To: "a@example.com", Subject: "Pesanan dikonfirmasi — Rp 1.000.000", Text: "ok"}); err != nil {
		t.Fatal(err)
	}
	data := server.sent()[0].data
	if !strings.Contains(data, "Subject: =?utf-8?q?") {
		t.Fatalf("a non-ASCII subject must be encoded:\n%s", data)
	}
}

func TestSMTPSenderAuthenticatesWhenCredentialsAreSet(t *testing.T) {
	server := startSMTP(t)
	if err := newSender(server, "mailer", "s3cret").Send(context.Background(), Message{To: "a@example.com", Subject: "Hi", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := server.sent()[0].auth; got != "|mailer|s3cret" {
		t.Fatalf("auth %q", got)
	}

	none := startSMTP(t)
	if err := newSender(none, "", "").Send(context.Background(), Message{To: "a@example.com", Subject: "Hi", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := none.sent()[0].auth; got != "" {
		t.Fatalf("no credentials must mean no AUTH, got %q", got)
	}
}

func TestSMTPSenderRejectsHeaderInjection(t *testing.T) {
	server := startSMTP(t)
	sender := newSender(server, "", "")
	for name, message := range map[string]Message{
		"newline in subject":   {To: "a@example.com", Subject: "Hi\r\nBcc: victim@example.com", Text: "x"},
		"newline in recipient": {To: "a@example.com\r\nBcc: victim@example.com", Subject: "Hi", Text: "x"},
		"empty recipient":      {To: "", Subject: "Hi", Text: "x"},
		"empty subject":        {To: "a@example.com", Subject: "", Text: "x"},
	} {
		if err := sender.Send(context.Background(), message); err == nil {
			t.Errorf("%s: must be rejected", name)
		}
	}
	if len(server.sent()) != 0 {
		t.Fatal("nothing may reach the server")
	}
}

func TestSMTPSenderReportsServerRefusal(t *testing.T) {
	server := startSMTP(t)
	server.rejectTo.Store(true)
	err := newSender(server, "", "").Send(context.Background(), Message{To: "ghost@example.com", Subject: "Hi", Text: "x"})
	if err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("want the 550 refusal, got %v", err)
	}
	if len(server.sent()) != 0 {
		t.Fatal("a refused recipient must not be delivered")
	}
}

func TestSMTPSenderFailsWhenNobodyListens(t *testing.T) {
	listener, _ := net.Listen("tcp", "127.0.0.1:0")
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	sender := New(Config{Host: "127.0.0.1", Port: port, From: "noreply@rent.test"})
	if err := sender.Send(context.Background(), Message{To: "a@example.com", Subject: "Hi", Text: "x"}); err == nil {
		t.Fatal("a closed port must be an error")
	}
}

func TestSMTPSenderStopsWaitingWhenTheContextExpires(t *testing.T) {
	server := startSMTP(t)
	server.stall.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := newSender(server, "", "").Send(ctx, Message{To: "a@example.com", Subject: "Hi", Text: "x"})
	if err == nil {
		t.Fatal("a stalled server must be an error")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("took %s, the context deadline was ignored", elapsed)
	}
}

func TestNewWithoutHostOrSenderIsDisabled(t *testing.T) {
	for name, config := range map[string]Config{
		"no host": {From: "a@example.com"},
		"no from": {Host: "localhost"},
		"nothing": {},
	} {
		err := New(config).Send(context.Background(), Message{To: "a@example.com", Subject: "Hi", Text: "x"})
		if !errors.Is(err, ErrNotConfigured) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestNewDefaultsToThePortForSubmission(t *testing.T) {
	sender := New(Config{Host: "smtp.example.com", From: "a@example.com"}).(*SMTPSender)
	if sender.config.Port != 587 {
		t.Fatalf("default port %d", sender.config.Port)
	}
	custom := New(Config{Host: "smtp.example.com", Port: 1025, From: "a@example.com"}).(*SMTPSender)
	if strconv.Itoa(custom.config.Port) != "1025" {
		t.Fatalf("custom port %d", custom.config.Port)
	}
}

type recordingSender struct {
	got chan Message
	err error
}

func (r recordingSender) Send(_ context.Context, message Message) error {
	r.got <- message
	return r.err
}

func TestDispatchSendsInTheBackground(t *testing.T) {
	sender := recordingSender{got: make(chan Message, 1)}
	Dispatch(sender, Message{To: "a@example.com", Subject: "Hi", Text: "x"})
	select {
	case message := <-sender.got:
		if message.To != "a@example.com" {
			t.Fatalf("got %+v", message)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the message was never sent")
	}
}

func TestDispatchSurvivesSenderFailures(t *testing.T) {
	for _, err := range []error{errors.New("boom"), ErrNotConfigured} {
		sender := recordingSender{got: make(chan Message, 1), err: err}
		Dispatch(sender, Message{To: "a@example.com", Subject: "Hi", Text: "x"})
		select {
		case <-sender.got:
		case <-time.After(2 * time.Second):
			t.Fatalf("%v: never attempted", err)
		}
	}
}

func TestFormatMessageNormalisesLineEndings(t *testing.T) {
	raw := string(formatMessage("noreply@rent.test", Message{To: "a@example.com", Subject: "Hi", Text: "a\nb\r\nc"}))
	if strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), "\n") {
		t.Fatalf("bare LF in the message:\n%q", raw)
	}
	if !strings.HasSuffix(raw, "a\r\nb\r\nc\r\n") {
		t.Fatalf("body mangled: %q", raw)
	}
}
