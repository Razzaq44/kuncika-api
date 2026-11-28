package app_test

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"testing"
	"time"

	"go-rent/api/internal/mailer"
)

type recordingMailer struct {
	mu       sync.Mutex
	messages []mailer.Message
	failWith error
}

var fakeMail = &recordingMailer{}

var emailTokenPattern = regexp.MustCompile(`token=([A-Za-z0-9_-]+)`)

func (m *recordingMailer) Send(_ context.Context, message mailer.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failWith != nil {
		return m.failWith
	}
	m.messages = append(m.messages, message)
	return nil
}

func (m *recordingMailer) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = nil
	m.failWith = nil
}

func (m *recordingMailer) failSends(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failWith = err
}

func (m *recordingMailer) matching(to, subject string) []mailer.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []mailer.Message
	for _, message := range m.messages {
		if message.To == to && message.Subject == subject {
			found = append(found, message)
		}
	}
	return found
}

func waitForMail(t *testing.T, to, subject string, count int) []mailer.Message {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if found := fakeMail.matching(to, subject); len(found) >= count {
			return found
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d %q emails to %s, got %d", count, subject, to, len(fakeMail.matching(to, subject)))
	return nil
}

func expectNoMail(t *testing.T, to, subject string) {
	t.Helper()
	settleMail()
	if found := fakeMail.matching(to, subject); len(found) > 0 {
		t.Fatalf("no %q email to %s expected, got %d", subject, to, len(found))
	}
}

func tokenIn(t *testing.T, message mailer.Message) string {
	t.Helper()
	match := emailTokenPattern.FindStringSubmatch(message.Text)
	if match == nil {
		t.Fatalf("no token link in the email:\n%s", message.Text)
	}
	return match[1]
}

var errMailDown = errors.New("smtp is down")

func settleMail() {
	time.Sleep(200 * time.Millisecond)
}
