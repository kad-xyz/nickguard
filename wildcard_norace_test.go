//go:build !race

package nickguard_test

import "time"

// maskedTimeLimit bounds the long masked-nickname tests.
const maskedTimeLimit = 200 * time.Millisecond
