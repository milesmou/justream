//go:build !fast

package app

import "testing"

func skipSlowUI(t *testing.T) {
	t.Helper()
}
