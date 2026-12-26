package statementcapture

import "slices"

// Aliases are the accounts a statement can fill.
func (j *job) Aliases() []string { return slices.Clone(j.aliases) }
