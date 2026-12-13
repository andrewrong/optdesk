package main

import (
	"context"
	"fmt"
	"io"

	"github.com/andrewrong/optdesk/internal/store/instrument"
)

// sourceIdentifier is one identifier of an instrument at a source, as master.instrument_identifier holds it.
type sourceIdentifier struct {
	Type, Name, Scheme, Value string
}

// listSourceIdentifiersDefault binds instrument.OpenSourceIdentifiers to deps.listSourceIdentifiers.
func listSourceIdentifiersDefault(ctx context.Context, dsn string) ([]sourceIdentifier, error) {
	s, err := instrument.OpenSourceIdentifiers(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	rows, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sourceIdentifier, 0, len(rows))
	for _, r := range rows {
		out = append(out, sourceIdentifier(r))
	}
	return out, nil
}

// printSourceIdentifiers lists, per instrument, the identifier at each source (from the identifier table). With no
// DSN, it says so and prints no list; a read error is returned.
func (a *app) printSourceIdentifiers(ctx context.Context, w io.Writer) error {
	env, err := a.envFile()
	if err != nil {
		fmt.Fprintf(w, "identifiers: not listed, the env file cannot be read\n")
		return nil
	}
	dsn := env[pagesDSNName]
	if dsn == "" || a.deps.listSourceIdentifiers == nil {
		fmt.Fprintf(w, "identifiers: not listed, %s is not set\n", pagesDSNName)
		return nil
	}
	rows, err := a.deps.listSourceIdentifiers(ctx, dsn)
	if err != nil {
		return causefDSN(err, dsn, "sources show: could not read the identifier table")
	}
	fmt.Fprintln(w, "identifiers (master.instrument_identifier):")
	for _, r := range rows {
		fmt.Fprintf(w, "%s/%s %s = %s\n", r.Type, r.Name, r.Scheme, r.Value)
	}
	return nil
}
