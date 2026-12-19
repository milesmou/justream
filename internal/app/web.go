package app

import (
	"errors"

	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
)

// call runs fn on the UI goroutine and waits for it; not from there.
// On a real window it uses RunOnMain so non-visual state updates (web busy/idle)
// do not trigger redundant full UI frame redraws.
func (a *app) call(fn func()) {
	if a.win != nil {
		mygo.RunOnMain(fn)
		return
	}
	done := make(chan struct{})
	a.post(func() { fn(); close(done) })
	<-done
}

// readMark is a session cookie kept in WebKit's store for no site: a read
// that holds it is whole. WebKit answers a read with no cookies and no error
// right after its network process restarts (3 runs of 3 on macOS 27.2,
// 2026-11-27), and on WebKit 26 at the first read of a cold start, until a
// cookie is written (Capacitor #8700, measured on iOS 26.5). Taken for the
// store, such a read lost the login at launch: cookies.json went and the
// login showed, every launch (#4). WebView2 has shown neither, and keeps no mark.
var readMark = mygo.Cookie{Name: "mydouyin_whole_read", Value: "1", Domain: "whole-read.mydouyin.invalid", Path: "/"}

func isReadMark(k mygo.Cookie) bool { return k.Name == readMark.Name }

// wholeRead is a read of list that holds the mark, which it sets once when
// the first read misses it; with no mark, list's first answer.
func wholeRead(list func() ([]mygo.Cookie, error), mark func() error) ([]mygo.Cookie, error) {
	cs, err := list()
	if err != nil || mark == nil || slices.ContainsFunc(cs, isReadMark) {
		return cs, err
	}
	if err := mark(); err != nil {
		return nil, err
	}
	if cs, err = list(); err == nil && !slices.ContainsFunc(cs, isReadMark) {
		err = errors.New("WebKit 的 cookie 没读全")
	}
	return cs, err
}

// siteCookies are the default store's cookies of site and its subdomains,
// from a whole read.
func siteCookies(site string) ([]mygo.Cookie, error) {
	return sessionCookies(mygo.DefaultSession(), site)
}

// sessionCookies are siteCookies of the store of s, nil the default one.
func sessionCookies(s *mygo.Session, site string) ([]mygo.Cookie, error) {
	if s == nil {
		s = mygo.DefaultSession()
	}
	var mark func() error
	if runtime.GOOS == "darwin" {
		mark = func() error { return s.Cookies.Set(readMark) }
	}
	all, err := wholeRead(func() ([]mygo.Cookie, error) { return s.Cookies.List(mygo.CookieFilter{}) }, mark)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(k mygo.Cookie) bool {
		host := strings.TrimPrefix(k.Domain, ".")
		return host != site && !strings.HasSuffix(host, "."+site)
	}), nil
}

var safariUA = func() string {
	if runtime.GOOS == "darwin" {
		return "Version/27.2 Safari/605.1.15"
	}
	return ""
}()
