package notify

// The state words of broker.Health of a gateway without a connection.
const (
	stateSoftLost = "soft_lost"
	stateDown     = "down"
)

// factOf is FactOf.
func factOf(alias string, answered bool, state string, farms []GatewayFarm) GatewayFact {
	f := GatewayFact{Gateway: alias}
	if !answered || state == stateSoftLost || state == stateDown {
		for _, fm := range farms {
			if fm.Name == FarmConn {
				f.Down, f.Farm, f.Since = true, FarmConn, fm.Since
			}
		}
		return f
	}
	if state == StateUp {
		f.Up = true
		return f
	}
	if state != StateFarmBroken {
		return f
	}
	f.Down = true
	for _, fm := range farms {
		if !fm.Up && (f.Farm == "" || fm.Since.Before(f.Since)) {
			f.Farm, f.Since = fm.Name, fm.Since
		}
	}
	return f
}
