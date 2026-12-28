//go:build !android && !headless && (windows || darwin || linux)

package media

func (l *Live) subtitleSource() subtitleLocation {
	if l == nil {
		return subtitleLocation{}
	}
	return l.subtitleInput
}
