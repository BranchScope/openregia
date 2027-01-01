package guard

import "testing"

func TestCatch(t *testing.T) {
	func() {
		defer Catch("here")
		var none []int
		_ = none[len(none)]
	}()
}
