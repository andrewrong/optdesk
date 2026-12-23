package main

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/notify"
	"github.com/andrewrong/optdesk/internal/store"
)

// rejectAlerter sends one Chinese alert for the rejections of a write, one line per underlying. An underlying is
// told once a day: it is marked sent only after a send that lists it.
type rejectAlerter struct {
	sender notify.Sender
	sent   store.SentStore
	log    *slog.Logger
}

// rejectTextSource is the Chinese text of the alert. It is a template file, not a Go string: the Go trees of cmd/ot
// hold no Chinese (english_test.go), and the text is the owner's wording of the requirement.
//
//go:embed candidate_reject_summary_zh.tmpl
var rejectTextSource string

var rejectText = template.Must(template.New("reject").Parse(rejectTextSource))

func rejectRuleID(r candidateRejection) string {
	return fmt.Sprintf("candidate_reject:%s:%d", r.Currency, r.UnderlyingID)
}

// maxRejectRunes is the longest text Telegram takes in one message.
const maxRejectRunes = 4096

// rejectSummary is the data of the alert template.
type rejectSummary struct {
	Total, More int
	Lines       []candidateRejection
}

// rejectMessage is the text for the rejections and how many of them it lists: all of them, unless the text would
// be too long to send. Then it lists the first ones that fit and counts the rest.
func rejectMessage(rej []candidateRejection) (string, int, error) {
	for n := len(rej); ; n-- {
		var b strings.Builder
		if err := rejectText.Execute(&b, rejectSummary{Total: len(rej), More: len(rej) - n, Lines: rej[:n]}); err != nil {
			return "", 0, fmt.Errorf("format candidate reject alert: %w", err)
		}
		if text := strings.TrimSpace(b.String()); n == 0 || utf8.RuneCountInString(text) <= maxRejectRunes {
			return text, n, nil
		}
	}
}

func (a rejectAlerter) RejectAll(ctx context.Context, rej []candidateRejection) {
	fresh, err := a.unsent(ctx, rej)
	if err != nil {
		a.warn("read sent marks failed", err)
		return
	}
	if len(fresh) == 0 {
		return
	}
	text, listed, err := rejectMessage(fresh)
	if err != nil {
		a.warn("format candidate reject alert failed", err)
		return
	}
	if err := a.sender.Send(ctx, text); err != nil {
		a.warn("send candidate reject alert failed", err)
		return
	}
	for _, r := range fresh[:listed] {
		if err := a.sent.MarkSent(ctx, rejectRuleID(r), contracts.Day(r.Day)); err != nil {
			a.warn("mark candidate reject alert sent failed", err)
		}
	}
}

// unsent is the rejections whose underlying has no sent mark of its day yet, the first of each underlying and day.
func (a rejectAlerter) unsent(ctx context.Context, rej []candidateRejection) ([]candidateRejection, error) {
	from := contracts.Day(rej[0].Day)
	for _, r := range rej {
		from = min(from, contracts.Day(r.Day))
	}
	marks, err := a.sent.SentSince(ctx, from)
	if err != nil {
		return nil, err
	}
	told := map[store.SentMark]bool{}
	for _, m := range marks {
		told[store.SentMark{RuleID: m.RuleID, Day: m.Day}] = true
	}
	var out []candidateRejection
	for _, r := range rej {
		k := store.SentMark{RuleID: rejectRuleID(r), Day: contracts.Day(r.Day)}
		if !told[k] {
			told[k] = true
			out = append(out, r)
		}
	}
	return out, nil
}

func (a rejectAlerter) warn(msg string, err error) {
	if a.log != nil {
		a.log.Warn(msg, "component", "ot", "job", jobOptionCandidates, "err", causeText(err))
	}
}

// lazySentAlerter opens the sent-mark store for the rejections of one write and closes it again: rejections are rare and the job
// holds no connection to the alerts database otherwise.
type lazySentAlerter struct {
	open   func() (store.SentStore, error)
	sender notify.Sender
	log    *slog.Logger
}

func (l lazySentAlerter) RejectAll(ctx context.Context, rej []candidateRejection) {
	sent, err := l.open()
	if err != nil {
		l.log.Warn("open sent store for the candidate reject alert failed", "component", "ot", "job", jobOptionCandidates, "err", causeText(err))
		return
	}
	defer func() { _ = sent.Close() }()
	rejectAlerter{sender: l.sender, sent: sent, log: l.log}.RejectAll(ctx, rej)
}
