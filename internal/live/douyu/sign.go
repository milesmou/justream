package douyu

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	signCacheTTL        = 20 * time.Minute
	maxSignCacheEntries = 32
)

type signCacheEntry struct {
	rid       string
	signer    *nativeSigner
	expiresAt time.Time
}

type signerCache struct {
	mu    sync.Mutex
	order *list.List
	items map[string]*list.Element
}

func newSignerCache() *signerCache {
	return &signerCache{
		order: list.New(),
		items: make(map[string]*list.Element, maxSignCacheEntries),
	}
}

func (s *signerCache) get(rid string, now time.Time) (*nativeSigner, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	elem, ok := s.items[rid]
	if !ok {
		return nil, false
	}
	entry := elem.Value.(*signCacheEntry)
	if !now.Before(entry.expiresAt) {
		s.order.Remove(elem)
		delete(s.items, rid)
		return nil, false
	}
	s.order.MoveToFront(elem)
	return entry.signer, true
}

func (s *signerCache) put(rid string, signer *nativeSigner, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exp := now.Add(signCacheTTL)
	if elem, ok := s.items[rid]; ok {
		entry := elem.Value.(*signCacheEntry)
		entry.signer = signer
		entry.expiresAt = exp
		s.order.MoveToFront(elem)
		return
	}

	for elem := s.order.Back(); elem != nil && s.order.Len() >= maxSignCacheEntries; {
		prev := elem.Prev()
		entry := elem.Value.(*signCacheEntry)
		if !now.Before(entry.expiresAt) {
			s.order.Remove(elem)
			delete(s.items, entry.rid)
		}
		elem = prev
	}
	for s.order.Len() >= maxSignCacheEntries {
		back := s.order.Back()
		if back == nil {
			break
		}
		evicted := back.Value.(*signCacheEntry)
		s.order.Remove(back)
		delete(s.items, evicted.rid)
	}

	elem := s.order.PushFront(&signCacheEntry{
		rid:       rid,
		signer:    signer,
		expiresAt: exp,
	})
	s.items[rid] = elem
}

func (s *signerCache) delete(rid string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if elem, ok := s.items[rid]; ok {
		s.order.Remove(elem)
		delete(s.items, rid)
	}
}

func (s *signerCache) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.order.Len()
}

// Sign parses (or reuses a cached native signer for) the room's homeH5Enc
// response and computes v=...&did=...&tt=...&sign={32hex} in pure Go.
func (c *Client) Sign(ctx context.Context, realRID, did string, ts int64) (string, error) {
	query, _, err := c.signWithCache(ctx, realRID, did, ts, false)
	return query, err
}

// InvalidateSignCache removes a room's parsed homeH5Enc signer from the cache.
func (c *Client) InvalidateSignCache(realRID string) {
	c.signCache.delete(strings.TrimSpace(realRID))
}

func (c *Client) signWithCache(ctx context.Context, realRID, did string, ts int64, forceRefresh bool) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	realRID = strings.TrimSpace(realRID)
	if realRID == "" {
		return "", false, errors.New("douyu: empty real room id")
	}
	if did == "" {
		did = c.resolveDID()
	}

	now := c.now()
	if !forceRefresh {
		if signer, ok := c.signCache.get(realRID, now); ok {
			if err := ctx.Err(); err != nil {
				return "", true, err
			}
			return signer.sign(realRID, did, ts), true, nil
		}
	} else {
		c.signCache.delete(realRID)
	}

	jsCode, err := c.fetchHomeH5Enc(ctx, realRID)
	if err != nil {
		return "", false, err
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	signer, err := parseNativeSigner(realRID, jsCode)
	if err != nil {
		return "", false, err
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	c.signCache.put(realRID, signer, c.now())
	return signer.sign(realRID, did, ts), false, nil
}

func (c *Client) fetchHomeH5Enc(ctx context.Context, realRID string) (string, error) {
	endpoint := strings.TrimRight(c.webBase(), "/") + "/swf_api/homeH5Enc?rids=" + url.QueryEscape(realRID)
	body, err := c.doGet(ctx, endpoint, DesktopUA, c.roomReferer(realRID), c.cookie())
	if err != nil {
		return "", err
	}
	var res struct {
		Error int               `json:"error"`
		Msg   string            `json:"msg"`
		Data  map[string]string `json:"data"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("douyu: decode homeH5Enc response: %w", err)
	}
	if res.Error != 0 && len(res.Data) == 0 {
		return "", fmt.Errorf("douyu: homeH5Enc error %d: %s", res.Error, res.Msg)
	}
	code := strings.TrimSpace(res.Data["room"+realRID])
	if code == "" {
		return "", fmt.Errorf("douyu: missing room%s script in homeH5Enc", realRID)
	}
	return code, nil
}
