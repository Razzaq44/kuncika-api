package mailer

import (
	"context"
	"errors"
	"testing"
)

type captureSender struct {
	messages []Message
	err      error
}

func (c *captureSender) Send(_ context.Context, message Message) error {
	c.messages = append(c.messages, message)
	return c.err
}

func TestWithFooter(t *testing.T) {
	cases := []struct {
		name   string
		footer string
		text   string
		want   string
	}{
		{"a footer is added after a signature delimiter", "Acme Rentals", "Hello,\n\nbody\n", "Hello,\n\nbody\n\n-- \nAcme Rentals\n"},
		{"an empty footer adds nothing", "", "Hello,\n\nbody\n", "Hello,\n\nbody\n"},
		{"an empty body still gets the footer", "Acme", "", "\n-- \nAcme\n"},
		{"accents and symbols are kept", "PT Maju — Jl. Baru №5", "x\n", "x\n\n-- \nPT Maju — Jl. Baru №5\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inner := &captureSender{}
			sender := WithFooter(inner, func(context.Context) string { return tc.footer })
			original := Message{To: "budi@example.com", Subject: "Hello", Text: tc.text}
			if err := sender.Send(context.Background(), original); err != nil {
				t.Fatal(err)
			}
			if len(inner.messages) != 1 || inner.messages[0].Text != tc.want {
				t.Fatalf("got %q, want %q", inner.messages, tc.want)
			}
			if inner.messages[0].To != original.To || inner.messages[0].Subject != original.Subject {
				t.Fatalf("only the text may change: %+v", inner.messages[0])
			}
			if original.Text != tc.text {
				t.Fatal("the caller's message must not change")
			}
		})
	}
}

func TestWithFooterPassesTheContextAndTheError(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "marker")
	var seen any
	failure := errors.New("smtp is down")
	inner := &captureSender{err: failure}

	sender := WithFooter(inner, func(ctx context.Context) string {
		seen = ctx.Value(key{})
		return "Acme"
	})
	if err := sender.Send(ctx, Message{To: "a@b.c", Subject: "s", Text: "t"}); !errors.Is(err, failure) {
		t.Fatalf("got %v, want the sender's error", err)
	}
	if seen != "marker" {
		t.Fatal("the footer source must receive the send context")
	}
}

func TestWithFooterKeepsANotConfiguredSender(t *testing.T) {
	sender := WithFooter(New(Config{}), func(context.Context) string { return "Acme" })
	if err := sender.Send(context.Background(), Message{To: "a@b.c", Subject: "s", Text: "t"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("got %v, want ErrNotConfigured", err)
	}
}
