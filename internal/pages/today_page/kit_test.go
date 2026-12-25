package today_page_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/today_page"
)

type view struct {
	DateText string `json:"date_text"`
	Summary  struct {
		Sentence string
		Cards    []struct{ Key, Value, Note string }
	}
	Macro struct {
		Environment struct {
			Sentence, Reason string
			Rows             []struct{ Key, Value, Change, Effect, Text string }
		}
		Sectors struct {
			Reason string
			Rows   []struct{ Name, Text string }
		}
		Trend struct{ Reason string }
	}
	Company struct {
		Changes struct {
			Sentence, Reason string
			Rows             []struct{ Key, Name, Move, What, Note string }
		}
		Nearest struct {
			Sentence, Reason string
			Rows             []struct{ Key, Distance string }
		}
	}
	Account struct {
		Sentence, Reason string
		Items            []struct{ Tag, Title string }
	}
	Coming struct {
		Reason string
		Rows   []struct{ Date, Text, Note string }
	}
}

func build(t *testing.T, in today_page.Input) view {
	t.Helper()
	in.Now, in.Today = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), "2026-12-25"
	raw, err := today_page.Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var v view
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
