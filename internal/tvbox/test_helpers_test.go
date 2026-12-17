package tvbox

import "testing"

func resetEveryfilmCache(t *testing.T) {
	t.Helper()
	clear := func() {
		everyfilmCache.Lock()
		everyfilmCache.m = map[string]everyfilmEntry{}
		everyfilmCache.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

func setBase(t *testing.T, p *string, v string) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}
