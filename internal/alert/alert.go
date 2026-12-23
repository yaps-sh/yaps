// Package alert tells admins about new reports through a webhook.
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/yaps-sh/yaps/internal/config"
)

const (
	queueSize = 100
	attempts  = 4
)

type Report struct {
	PasteID string
	Reason  string
	Hidden  bool
	// Open counts every open report about the paste, with this one.
	Open int64
}

type Notifier struct {
	webhook string
	format  string
	baseURL string
	queue   chan Report
	client  *http.Client
	// retryAfter doubles after every failed attempt.
	retryAfter time.Duration
}

func New(cfg config.AlertsConfig, baseURL string) *Notifier {
	webhook := cfg.WebhookURL
	if cfg.Format == config.AlertsDiscord {
		webhook = withComponents(webhook)
	}

	return &Notifier{
		webhook:    webhook,
		format:     cfg.Format,
		baseURL:    baseURL,
		queue:      make(chan Report, queueSize),
		retryAfter: 10 * time.Second,
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Send never waits, so a slow webhook can't hold up the person reporting.
func (n *Notifier) Send(r Report) {
	select {
	case n.queue <- r:
	default:
		slog.Warn("too many alerts are waiting, so one was dropped", "paste", r.PasteID)
	}
}

func (n *Notifier) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-n.queue:
			if err := n.deliver(ctx, r); err != nil && ctx.Err() == nil {
				slog.Warn("failed to send an alert about a report", "paste", r.PasteID, "err", err)
			}
		}
	}
}

func (n *Notifier) deliver(ctx context.Context, r Report) error {
	body, err := json.Marshal(n.message(r))
	if err != nil {
		return err
	}

	wait := n.retryAfter
	for attempt := 1; ; attempt++ {
		err := n.post(ctx, body)
		if err == nil || attempt == attempts {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}

		wait *= 2
	}
}

// message leaves out everything people wrote, because it goes to another
// service.
func (n *Notifier) message(r Report) any {
	link := n.baseURL + "/admin/pastes/" + r.PasteID
	if n.format == config.AlertsJSON {
		return map[string]any{
			"event":    "report",
			"reason":   r.Reason,
			"paste_id": r.PasteID,
			"hidden":   r.Hidden,
			"open":     r.Open,
			"url":      link,
		}
	}

	return discordMessage(r, link, n.baseURL+"/admin/reports")
}

func (n *Notifier) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.webhook, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid webhook URL")
	}

	req.Header.Set("Content-Type", "application/json")
	res, err := n.client.Do(req)
	if err != nil {
		// The error text has the webhook URL in it, which is a secret.
		var failed *url.Error
		if errors.As(err, &failed) {
			return failed.Err
		}

		return errors.New("request failed")
	}

	defer func() { _ = res.Body.Close() }()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
	if res.StatusCode >= 300 {
		return fmt.Errorf("the webhook answered %s: %s", res.Status, answer)
	}

	return nil
}
