package accountcapture

import "slices"

// Aliases are the accounts a run captures.
func (j *job) Aliases() []string { return slices.Clone(j.aliases) }
