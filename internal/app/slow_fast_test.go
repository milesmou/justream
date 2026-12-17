//go:build fast

package app

import "testing"

func skipSlowUI(t *testing.T) {
	t.Helper()
	t.Skip("slow UI test skipped by fast build tag")
}
