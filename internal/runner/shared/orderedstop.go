package shared

import "errors"

// ErrOrderedStop is the cause of a context cancelled because the process was told to stop (SIGTERM, an
// interrupt, a replaced executable), not because the work failed. A run cut with this cause is recorded
// with the reason ordered_stop, which counts toward neither the two-run cap nor the crash brake.
var ErrOrderedStop = errors.New("ordered stop")

// ErrFenceLost is the cause of a context cancelled because the instance fence was lost. A run cut by it
// writes nothing more: its row stays running and the scheduler that takes the fence next closes it.
// It answers FenceLost, so that a package that may not import this one can tell it from another cause.
var ErrFenceLost error = fenceLost{}

type fenceLost struct{}

func (fenceLost) Error() string   { return "instance fence lost" }
func (fenceLost) FenceLost() bool { return true }
