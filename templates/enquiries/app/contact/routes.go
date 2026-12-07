// Package contact delivers enquiries from the marketing site to the site's inbox.
package contact

import (
	"context"
	"fmt"
	"net/mail"
	"sync"
	"time"

	"github.com/flakerimi/weft/warp"
	wmail "github.com/flakerimi/weft/warp/mail"
)

// The form needs no sign-in, and its mail shares a queue with the login's
// links, so each client may send only a few enquiries an hour: past that the
// answer is 429, and the queue stays free for sign-in, sign-up and reset mail.
const (
	maxEnquiries = 5
	window       = time.Hour
	maxClients   = 10_000 // clients remembered; past this the oldest windows go first
)

type module struct{}

func Module() warp.Module   { return module{} }
func (module) Name() string { return "contact" }

type Enquiry struct {
	Email   string `json:"email" warp:"required,email,max=254"`
	Plan    string `json:"plan" warp:"required,enum=Starter|Shop|Several shops"`
	Message string `json:"message" warp:"max=2000"`
}

type Receipt struct {
	Logged bool `json:"logged"`
}

func (module) Register(app *warp.App) error {
	sender := wmail.For(app)
	to := app.Config().Get("CONTACT_EMAIL")
	if to == "" && app.Config().Get("MAIL") != "smtp" {
		to = "contact@example.org"
	}
	if _, err := mail.ParseAddress(to); err != nil {
		return fmt.Errorf("CONTACT_EMAIL in .env must name the inbox that receives plan enquiries")
	}
	limit := &limiter{seen: map[string]*count{}}
	warp.Post(app, "/contact", func(ctx context.Context, enquiry Enquiry) (Receipt, error) {
		if !limit.take(app.ClientKey(warp.Request(ctx)), time.Now()) {
			return Receipt{}, warp.TooMany("Too many enquiries from here: try again in an hour.")
		}
		msg := wmail.Message{To: to, Subject: "New plan enquiry", Text: fmt.Sprintf("Plan: %s\nReply to: %s\n\n%s", enquiry.Plan, enquiry.Email, enquiry.Message)}
		err := sender.Send(ctx, msg)
		return Receipt{Logged: sender.Logged()}, err
	}, warp.Name("enquire"))
	return nil
}

type count struct {
	start time.Time
	n     int
}

// limiter counts enquiries per client, maxEnquiries in a window that begins
// at the first, in memory and for this process only.
type limiter struct {
	mu   sync.Mutex
	seen map[string]*count
}

func (l *limiter) take(client string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.seen[client]
	if c == nil || now.Sub(c.start) >= window {
		if c == nil && len(l.seen) >= maxClients {
			l.forget(now)
		}
		c = &count{start: now}
		l.seen[client] = c
	}
	if c.n >= maxEnquiries {
		return false
	}
	c.n++
	return true
}

// forget drops the windows that have ended, and if none has, the oldest one.
func (l *limiter) forget(now time.Time) {
	var oldest string
	for k, c := range l.seen {
		if now.Sub(c.start) >= window {
			delete(l.seen, k)
		} else if oldest == "" || c.start.Before(l.seen[oldest].start) {
			oldest = k
		}
	}
	if len(l.seen) >= maxClients {
		delete(l.seen, oldest)
	}
}
