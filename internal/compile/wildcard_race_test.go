//go:build race

package compile

import "time"

// maskedTimeLimit bounds the long masked-nickname tests; the race detector
// slows the code down several times.
const maskedTimeLimit = time.Second
