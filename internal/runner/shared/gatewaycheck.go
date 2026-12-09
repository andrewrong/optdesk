package shared

import "context"

// GatewayCheck tells whether the gateway has no connection (ops.gateway_state down) or the broker is not
// reachable. An answer that cannot be read is false: a key is never ended unfillable on a guess.
type GatewayCheck interface {
	Down(ctx context.Context) bool
}
