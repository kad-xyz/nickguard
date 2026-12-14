//go:build !race

package compile

import "time"

// maskedTimeLimit bounds the long masked-nickname tests.
const maskedTimeLimit = 200 * time.Millisecond
