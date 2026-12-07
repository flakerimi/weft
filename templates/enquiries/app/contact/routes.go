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
// links, so enquiries are limited twice, in memory, by this process: five an
// hour from one client, and fifty an hour from everyone together. Past either
// the answer is 429, so many clients at once still send at most fifty
// messages into the queue in each hour's window (the windows are fixed, so
// up to a hundred can come either side of one's end).
const (
	maxEnquiries = 5
	maxTotal     = 50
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
	limit := newLimiter(maxEnquiries, maxTotal)
	warp.Post(app, "/contact", func(ctx context.Context, enquiry Enquiry) (Receipt, error) {
		if !limit.take(app.ClientKey(warp.Request(ctx)), time.Now()) {
			return Receipt{}, warp.TooMany("Too many enquiries just now: try again later.")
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

// limiter counts enquiries per client, perClient in a window that begins at
// the client's first, and from everyone, total in a window that begins at the
// first of all.
type limiter struct {
	perClient, total int

	mu   sync.Mutex
	all  count
	seen map[string]*count
}

func newLimiter(perClient, total int) *limiter {
	return &limiter{perClient: perClient, total: total, seen: map[string]*count{}}
}

// take counts one enquiry from client at now, or counts nothing and returns
// false when the client or everyone together has used up its window.
func (l *limiter) take(client string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.all.n == 0 || now.Sub(l.all.start) >= window {
		l.all = count{start: now}
	}
	c := l.seen[client]
	if c == nil || now.Sub(c.start) >= window {
		if c == nil && len(l.seen) >= maxClients {
			l.forget(now)
		}
		c = &count{start: now}
		l.seen[client] = c
	}
	if c.n >= l.perClient || l.all.n >= l.total {
		return false
	}
	c.n++
	l.all.n++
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
