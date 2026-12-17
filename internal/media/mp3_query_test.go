package media

import "testing"

func TestQueryNamesMP3(t *testing.T) {
	t.Parallel()
	for u, want := range map[string]bool{
		"https://v19.example/x/?mime_type=audio_mpeg&a=1233&rc=1": true,
		"https://v19.example/x/?mime_type=video_mp4":              false,
		"https://v19.example/x/":                                  false,
		"://bad":                                                  false,
	} {
		if got := queryNamesMP3(u); got != want {
			t.Errorf("queryNamesMP3(%q) = %v, want %v", u, got, want)
		}
	}
}
