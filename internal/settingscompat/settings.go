// Package settingscompat filters retired settings shared by desktop and companion.
package settingscompat

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

func retiredMode(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "douyin", "dy", "mydouyin", "fanqie", "fq", "novel", "myfanqie", "ximalaya", "xmly", "xm", "myximalaya":
		return true
	}
	return false
}

// Clean preserves the original bytes of unchanged settings, including recovery copies.
func Clean(raw []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("expected settings object")
	}
	if !RemoveRetired(doc) {
		return raw, nil
	}
	return json.MarshalIndent(doc, "", "  ")
}

// RemoveRetired also handles legacy files that have never been saved by this version.
// Keep unrelated extensions, including unknown source IDs.
func RemoveRetired(doc map[string]json.RawMessage) bool {
	changed := false
	for key, raw := range doc {
		name := strings.ToLower(key)
		switch name {
		case "douyinfilter", "douyindoubleclick", "douyindefaultspeed", "hidedouyinhot", "hidedouyinpicks",
			"skiplive", "skipads", "dockorder", "hiddendock", "hiddendouyinpicktabs", "hiddendouyinchannels",
			"followlatest", "quietlikes", "commentswidth", "companion", "companionmode",
			"fqfontsize", "fqlineheight", "fqpagewidth", "fqpapertheme", "fqreaderfont",
			"fqpageanimation", "fqpagemode", "fqspinestyle", "fqtapturn", "fqcommentslayout",
			"fqparabubbles", "fqcachelimitmb", "fqrecordhistory", "fqsidecarurl",
			"fqsidecarallowremote", "fqsidecarchapterpath", "fqtts", "tts":
			delete(doc, key)
		case "mode", "defaultmode":
			var id string
			if json.Unmarshal(raw, &id) != nil || !retiredMode(id) {
				continue
			}
			delete(doc, key)
		case "modeorder", "hiddenmodes", "knownmodes":
			var ids []string
			if json.Unmarshal(raw, &ids) != nil {
				continue
			}
			keep := slices.DeleteFunc(ids, retiredMode)
			if len(keep) == len(ids) {
				continue
			}
			doc[key], _ = json.Marshal(keep)
		case "isolatedsearch", "danmakubymode", "modespeeds", "keybindings":
			var items map[string]json.RawMessage
			if json.Unmarshal(raw, &items) != nil {
				continue
			}
			before := len(items)
			for id := range items {
				if name == "keybindings" {
					if keyID := strings.ToLower(id); !strings.HasPrefix(keyID, "fq_") && !strings.HasPrefix(keyID, "dy_") {
						continue
					}
				} else if !retiredMode(id) {
					continue
				}
				delete(items, id)
			}
			if before == len(items) {
				continue
			}
			doc[key], _ = json.Marshal(items)
		default:
			continue
		}
		changed = true
	}
	return changed
}
