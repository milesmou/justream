//go:build (darwin || linux) && !android && !headless

package media

// DialogueSeries is only used by Windows' native and split audio paths.
type DialogueSeries struct{}

func (*DialogueSeries) Activate(*Live, string, string) {}
