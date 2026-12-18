package liquidity_page

import (
	_ "embed"
	"fmt"
	"sync"

	"github.com/pelletier/go-toml/v2"

	"github.com/andrewrong/optdesk/internal/contracts"
)

//go:embed events.toml
var eventsFile []byte

// historyEvent is one dated event of events.toml.
type historyEvent struct {
	Day    contracts.Day `toml:"date"`
	Kind   string        `toml:"kind"`
	Text   string        `toml:"text"`
	Source string        `toml:"source"`
}

var loadEvents = sync.OnceValues(func() ([]historyEvent, error) {
	var d struct {
		Event []historyEvent `toml:"event"`
	}
	if err := toml.Unmarshal(eventsFile, &d); err != nil {
		return nil, fmt.Errorf("parse events.toml: %w", err)
	}
	for _, e := range d.Event {
		if e.Day == "" || e.Text == "" || e.Source == "" {
			return nil, fmt.Errorf("events.toml: event %q needs date, text and source", e.Day)
		}
		if w, bad := bannedWord(e.Text); bad {
			return nil, fmt.Errorf("events.toml: event %s uses the banned word %q", e.Day, w)
		}
	}
	return d.Event, nil
})
