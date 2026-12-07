// Package contact delivers enquiries from the marketing site to the site's inbox.
package contact

import (
	"context"
	"fmt"
	"net/mail"

	"github.com/flakerimi/weft/warp"
	wmail "github.com/flakerimi/weft/warp/mail"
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
	warp.Post(app, "/contact", func(ctx context.Context, enquiry Enquiry) (Receipt, error) {
		msg := wmail.Message{To: to, Subject: "New plan enquiry", Text: fmt.Sprintf("Plan: %s\nReply to: %s\n\n%s", enquiry.Plan, enquiry.Email, enquiry.Message)}
		err := sender.Send(ctx, msg)
		return Receipt{Logged: sender.Logged()}, err
	}, warp.Name("enquire"))
	return nil
}
