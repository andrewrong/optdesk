package optioneod

import (
	"errors"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// WithHistory sets the reader of the stored rows of a job built by this package and returns the same job: the rows of
// earlier sessions say which silent contracts nobody quotes. A nil h returns the job unchanged and any other job is
// an error. Call it once per job, before the first run.
func WithHistory(jb contracts.Job, h store.OptionEodReader) (contracts.Job, error) {
	j, ok := jb.(*job)
	if !ok {
		return nil, errors.New("optioneod: WithHistory takes a job built by this package")
	}
	if h != nil {
		j.history = h
	}
	return jb, nil
}
