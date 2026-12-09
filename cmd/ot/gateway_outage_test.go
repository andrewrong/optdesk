package main

import (
	"context"
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/gatewaystate"
)

func TestGatewayOutageDown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		rows []gatewaystate.State
		err  error
		want bool
	}{
		{"all down", []gatewaystate.State{{Alias: "a", Down: true}, {Alias: "b", Down: true}}, nil, true},
		{"one up", []gatewaystate.State{{Alias: "a", Down: true}, {Alias: "b"}}, nil, false},
		{"no rows", nil, nil, false},
		{"unreadable", nil, errors.New("db"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := gatewayOutage{read: func(context.Context) ([]gatewaystate.State, error) { return tc.rows, tc.err }}
			if got := g.Down(context.Background()); got != tc.want {
				t.Fatalf("Down = %v, want %v", got, tc.want)
			}
		})
	}
}
