package core

import (
	"context"
	"net/http"
	"strings"
)

// TVSourceInput is POST /api/v1/tvbox/sources: a subscription.
type TVSourceInput struct {
	Kind      string `json:"kind"` // sub
	Name      string `json:"name"`
	URL       string `json:"url"`
	UserAgent string `json:"userAgent,omitempty"`
}

type TVSourceAdded struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// tvboxAPI is what MyTV answers beyond the shared adapter: its sources and
// skip rules (contract §6, /api/v1/tvbox/*).
type tvboxAPI interface {
	// Sources is {subscriptions, activeSubId, sites, skippedType3, filterAds}.
	Sources(ctx context.Context) (any, error)
	AddSource(ctx context.Context, in TVSourceInput) (TVSourceAdded, error)
	RemoveSource(ctx context.Context, id, kind string) error
	ActivateSource(ctx context.Context, id string) error
	SetSkip(in TVSkipRule) error
}

func (c *Core) tvbox() (tvboxAPI, error) {
	a, err := c.modeLocked(ModeTVBox)
	if err != nil {
		return nil, err
	}
	t, ok := a.(tvboxAPI)
	if !ok {
		return nil, ErrUnsupported("MyTV 片源管理尚未接入")
	}
	return t, nil
}

func (c *Core) tvSources(r *http.Request) (any, error) {
	t, err := c.tvbox()
	if err != nil {
		return nil, err
	}
	return t.Sources(r.Context())
}

func (c *Core) tvAddSource(r *http.Request) (any, error) {
	var in TVSourceInput
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	return c.addTVSource(r.Context(), in)
}

// addTVSource adds in and tells the TV's screens.
func (c *Core) addTVSource(ctx context.Context, in TVSourceInput) (TVSourceAdded, error) {
	in.Kind, in.URL, in.UserAgent = strings.TrimSpace(in.Kind), strings.TrimSpace(in.URL), strings.TrimSpace(in.UserAgent)
	switch in.Kind {
	case "sub":
	default:
		return TVSourceAdded{}, errBadRequest("kind 只能是 sub")
	}
	if in.URL == "" {
		return TVSourceAdded{}, errBadRequest("缺少地址")
	}
	t, err := c.tvbox()
	if err != nil {
		return TVSourceAdded{}, err
	}
	added, err := t.AddSource(ctx, in)
	if err != nil {
		return added, err
	}
	return added, nil
}

func (c *Core) tvRemoveSource(r *http.Request) (any, error) {
	t, err := c.tvbox()
	if err != nil {
		return nil, err
	}
	if err := t.RemoveSource(r.Context(), r.PathValue("id"), r.URL.Query().Get("kind")); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func (c *Core) tvActivate(r *http.Request) (any, error) {
	t, err := c.tvbox()
	if err != nil {
		return nil, err
	}
	if err := t.ActivateSource(r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// TVSkipRule is POST /api/v1/tvbox/skip: the seconds left out at either end of
// each episode of the MyTV title ID, both 0 for none. The desktop shares it.
type TVSkipRule struct {
	ID       string `json:"id"`
	IntroSec int    `json:"introSec"`
	OutroSec int    `json:"outroSec"`
}

func (c *Core) tvSetSkip(r *http.Request) (any, error) {
	var in TVSkipRule
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	in.IntroSec, in.OutroSec = max(in.IntroSec, 0), max(in.OutroSec, 0)
	t, err := c.tvbox()
	if err != nil {
		return nil, err
	}
	if err := t.SetSkip(in); err != nil {
		return nil, err
	}
	return in, nil
}
