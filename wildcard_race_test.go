//go:build race

package nickguard_test

import "time"

// maskedTimeLimit bounds the long masked-nickname tests; the race detector
// slows the code down several times.
const maskedTimeLimit = time.Second
