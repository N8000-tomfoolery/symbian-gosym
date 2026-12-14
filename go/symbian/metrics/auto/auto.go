// Package auto publishes the program's runtime metrics (gosym/symbian/metrics) every 2 seconds. Import it for its
// side effect:
//
//	import _ "gosym/symbian/metrics/auto"
package auto

import (
	"time"

	"gosym/symbian/metrics"
)

func init() { metrics.Start(2 * time.Second) }
