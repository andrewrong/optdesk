package optioncandidates

import "github.com/andrewrong/optdesk/internal/instrumentclass"

// kindOfSec is the kind of a stored IBKR secType; empty for a word instrumentclass does not know.
func kindOfSec(sec string) instrumentclass.Kind {
	k, _ := instrumentclass.KindOfSecType(sec)
	return k
}
