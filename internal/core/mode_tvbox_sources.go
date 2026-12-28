package core

import (
	"context"
	"os"
	"strings"

	"douyin/internal/tvbox"
)

// --- /api/v1/tvbox/* ---

type tvboxSubView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	UserAgent string `json:"userAgent,omitempty"`
	Active    bool   `json:"active"`
}

type tvboxSiteView struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Searchable bool   `json:"searchable"`
	Active     bool   `json:"active"`
}

// Sources returns the configured MyTV subscriptions and the active
// subscription's sites once loaded (including type-3 diagnostics and ad filter).
func (t *tvboxMode) Sources(_ context.Context) (any, error) {
	st := t.store.LoadState()
	active, _ := activeSubscription(st)
	out := struct {
		Subscriptions []tvboxSubView  `json:"subscriptions"`
		ActiveSubID   string          `json:"activeSubId"`
		Sites         []tvboxSiteView `json:"sites"`
		SkippedType3  []string        `json:"skippedType3"`
		FilterAds     bool            `json:"filterAds"`
	}{
		Subscriptions: []tvboxSubView{}, Sites: []tvboxSiteView{},
		SkippedType3: []string{}, ActiveSubID: active.ID,
		FilterAds: st.AdsFiltered(),
	}
	for _, s := range st.Subscriptions {
		out.Subscriptions = append(out.Subscriptions, tvboxSubView{ID: s.ID, Name: s.Name, URL: s.URL, UserAgent: s.UserAgent, Active: s.ID == active.ID})
	}
	t.mu.Lock()
	cfg := t.cfg
	if !strings.HasPrefix(t.cfgKey, active.URL+"\x00") || !strings.HasSuffix(t.cfgKey, "\x00"+active.UserAgent) {
		cfg = nil
	}
	t.mu.Unlock()
	if cfg != nil {
		site, _ := t.activeSite(cfg)
		for _, s := range tvboxSites(cfg) {
			out.Sites = append(out.Sites, tvboxSiteView{Key: s.Key, Name: s.Name, Type: s.Type.Label(), Searchable: s.CanSearch(), Active: s.Key == site.Key})
		}
		out.SkippedType3 = append(out.SkippedType3, cfg.Diag.SkippedNames...)
	}
	return out, nil
}

// AddSource adds a subscription that loads and becomes active.
func (t *tvboxMode) AddSource(ctx context.Context, in TVSourceInput) (TVSourceAdded, error) {
	if in.Kind == "sub" {
		return t.addSubscription(ctx, in)
	}
	return TVSourceAdded{}, errBadRequest("kind 只能是 sub")
}

func (t *tvboxMode) addSubscription(ctx context.Context, in TVSourceInput) (TVSourceAdded, error) {
	t.cfgMu.Lock()
	defer t.cfgMu.Unlock()
	ua := strings.TrimSpace(in.UserAgent)
	lctx, cancel := context.WithTimeout(ctx, tvboxConfigTimeout)
	cfg, err := t.svc.LoadSubscription(lctx, tvbox.Subscription{Name: in.Name, URL: in.URL, UserAgent: ua}, "")
	cancel()
	if err == nil && cfg == nil {
		err = tvbox.ErrEmptySubscription
	}
	if err != nil {
		if os.IsNotExist(err) && !strings.Contains(in.URL, "://") {
			return TVSourceAdded{}, errBadRequest("这不是订阅地址：订阅地址一般以 http:// 或 https:// 开头")
		}
		failure := asError(tvboxErr(err))
		if failure.Code == "upstream" || failure.Code == "timeout" {
			failure.Message = tvbox.SubscriptionErrorMessage(err)
		}
		return TVSourceAdded{}, failure
	}
	sub, st, err := t.store.AddSubscriptionWithUA(in.Name, in.URL, ua)
	if err != nil {
		return TVSourceAdded{}, err
	}
	st.ActiveSubID, st.ActiveDepotURL, st.ActiveSiteKey = sub.ID, cfg.ActiveDepot, ""
	if err := t.store.SaveState(st); err != nil {
		return TVSourceAdded{}, err
	}
	t.setConfig(subConfigKey(sub, cfg.ActiveDepot), cfg)
	return TVSourceAdded{ID: sub.ID, Kind: "sub", Name: sub.Name}, nil
}

// RemoveSource removes subscription id.
func (t *tvboxMode) RemoveSource(_ context.Context, id, kind string) error {
	st := t.store.LoadState()
	if kind == "" || kind == "sub" {
		for _, s := range st.Subscriptions {
			if s.ID == id {
				_, err := t.store.RemoveSubscription(id)
				t.setConfig("", nil)
				return err
			}
		}
	}
	return errNotFound("没有这个片源")
}

// ActivateSource makes subscription id the one in use.
func (t *tvboxMode) ActivateSource(_ context.Context, id string) error {
	st := t.store.LoadState()
	for _, s := range st.Subscriptions {
		if s.ID != id {
			continue
		}
		if st.ActiveSubID != id {
			st.ActiveSubID, st.ActiveDepotURL, st.ActiveSiteKey = id, "", ""
			if err := t.store.SaveState(st); err != nil {
				return err
			}
		}
		return nil
	}
	return errNotFound("没有这个订阅")
}
