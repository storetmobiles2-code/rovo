package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/config"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// runAdmin handles `rovo admin bootstrap`. In dev and test the setup link is printed; anywhere
// else it is emailed through ROVO_SMTP_ADDR and never printed or logged, so a shell history or
// log line cannot replay it.
func runAdmin(ctx context.Context, cfg *config.Config, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "bootstrap" {
		return fmt.Errorf("usage: rovo admin bootstrap --email E --name N")
	}
	fs := flag.NewFlagSet("admin bootstrap", flag.ContinueOnError)
	fs.SetOutput(out)
	email := fs.String("email", "", "email of the first super admin")
	name := fs.String("name", "", "full name of the first super admin")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	host := adminHost(cfg)
	if host == "" {
		return fmt.Errorf("no admin host in ROVO_APP_HOSTS; cannot build the setup link")
	}
	if !cfg.DevLike() && cfg.SMTPAddr == "" {
		return fmt.Errorf("ROVO_SMTP_ADDR is required outside dev/test: the setup link is only ever emailed")
	}
	pool, err := db.NewPool(ctx, cfg.DatabaseURL, db.Options{MaxConns: 2, StatementTimeout: 30 * time.Second, ApplicationName: "rovo-admin"})
	if err != nil {
		return fmt.Errorf("db pool: %w", err)
	}
	defer pool.Close()

	res, err := identity.BootstrapAdmin(ctx, pool, *email, *name, clock.Real{}.Now())
	if err != nil {
		return err
	}
	scheme := "https"
	if !cfg.CookieSecure {
		scheme = "http"
	}
	// The token sits in the fragment so it never reaches a server log or a Referer header.
	link := fmt.Sprintf("%s://%s/setup#token=%s", scheme, host, res.Token)
	if cfg.DevLike() {
		_, err := fmt.Fprintf(out, "Super admin %s created. Setup link (expires %s):\n%s\n", res.Email,
			res.ExpiresAt.Format(time.RFC3339), link)
		return err
	}
	if err := sendSetupEmail(cfg, res.Email, link, res.ExpiresAt); err != nil {
		return fmt.Errorf("account created but the setup email failed (run bootstrap again for a new link): %w", err)
	}
	_, err = fmt.Fprintf(out, "Super admin %s created. The setup link was emailed to them and expires %s.\n", res.Email,
		res.ExpiresAt.Format(time.RFC3339))
	return err
}

// adminHost returns the configured admin console host (lowest, for a stable choice).
func adminHost(cfg *config.Config) string {
	best := ""
	for h, aud := range cfg.AppHosts {
		if aud == auth.AudienceAdmin && (best == "" || h < best) {
			best = h
		}
	}
	return best
}

func sendSetupEmail(cfg *config.Config, to, link string, expires time.Time) error {
	from := cfg.SMTPFrom
	envelopeFrom := from
	if i, j := strings.LastIndex(from, "<"), strings.LastIndex(from, ">"); i >= 0 && j > i {
		envelopeFrom = from[i+1 : j]
	}
	msg := strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: Set up your Rovo admin account",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"Hi,",
		"",
		"An admin account was created for you on Rovo. Open this link to choose a password and",
		"connect your authenticator app:",
		"",
		link,
		"",
		"The link works once and expires on " + expires.UTC().Format("2 Jan 2006 at 15:04 MST") + ".",
		"If you weren't expecting this, you can ignore this email.",
		"",
	}, "\r\n")
	var login smtp.Auth
	if cfg.SMTPUsername != "" {
		server, _, err := net.SplitHostPort(cfg.SMTPAddr)
		if err != nil {
			return fmt.Errorf("ROVO_SMTP_ADDR must be host:port: %w", err)
		}
		// PlainAuth refuses to send the password unless the connection is encrypted.
		login = smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, server)
	}
	return smtp.SendMail(cfg.SMTPAddr, login, envelopeFrom, []string{to}, []byte(msg))
}
