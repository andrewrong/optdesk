package main

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"strings"
	"text/template"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
)

// rejectAlerter sends one Chinese alert per rejected underlying and day, marked sent only after the send.
type rejectAlerter struct {
	sender notify.Sender
	sent   store.SentStore
	log    *slog.Logger
}

// rejectTextSource is the Chinese text of the alert. It is a template file, not a Go string: the Go trees of cmd/ot
// hold no Chinese (english_test.go), and the text is the owner's wording of the requirement.
//
//go:embed candidate_reject_zh.tmpl
var rejectTextSource string

var rejectText = template.Must(template.New("reject").Parse(rejectTextSource))

func rejectRuleID(r candidateRejection) string {
	return fmt.Sprintf("candidate_reject:%s:%d", r.Currency, r.UnderlyingID)
}

func (a rejectAlerter) Reject(ctx context.Context, r candidateRejection) {
	day, id := contracts.Day(r.Day), rejectRuleID(r)
	marks, err := a.sent.SentSince(ctx, day)
	if err != nil {
		a.warn("read sent marks failed", err)
		return
	}
	for _, m := range marks {
		if m.RuleID == id && m.Day == day {
			return
		}
	}
	var text strings.Builder
	if err := rejectText.Execute(&text, r); err != nil {
		a.warn("format candidate reject alert failed", err)
		return
	}
	if err := a.sender.Send(ctx, strings.TrimSpace(text.String())); err != nil {
		a.warn("send candidate reject alert failed", err)
		return
	}
	if err := a.sent.MarkSent(ctx, id, day); err != nil {
		a.warn("mark candidate reject alert sent failed", err)
	}
}

func (a rejectAlerter) warn(msg string, err error) {
	if a.log != nil {
		a.log.Warn(msg, "component", "ot", "job", jobOptionCandidates, "err", causeText(err))
	}
}

// lazySentAlerter opens the sent-mark store for one rejection and closes it again: rejections are rare and the job
// holds no connection to the alerts database otherwise.
type lazySentAlerter struct {
	open   func() (store.SentStore, error)
	sender notify.Sender
	log    *slog.Logger
}

func (l lazySentAlerter) Reject(ctx context.Context, r candidateRejection) {
	sent, err := l.open()
	if err != nil {
		l.log.Warn("open sent store for the candidate reject alert failed", "component", "ot", "job", jobOptionCandidates, "err", causeText(err))
		return
	}
	defer func() { _ = sent.Close() }()
	rejectAlerter{sender: l.sender, sent: sent, log: l.log}.Reject(ctx, r)
}
