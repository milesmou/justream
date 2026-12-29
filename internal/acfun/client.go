package acfun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"douyin/internal/netproxy"
)

const (
	DefaultBaseURL   = "https://www.acfun.cn"
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	maxResponseBytes = 8 << 20
	requestTimeout   = 15 * time.Second
)

// Config configures an AcFun official free VOD client.
type Config struct {
	BaseURL    string
	HTTPClient *http.Client
}

// Client fetches AcFun's public free bangumi/drama catalog, search, details,
// and direct HLS streams without requiring login or a JS engine.
type Client struct {
	baseURL string
	http    *http.Client
}

// CatalogItem is one card from AcFun's catalog or search results.
type CatalogItem struct {
	ID      string
	Title   string
	Cover   string
	Remarks string
	Area    string
	Year    string
}

// ListPage is one page of catalog or search results.
type ListPage struct {
	Items    []CatalogItem
	Page     int
	PageSize int
	Total    int
	HasMore  bool
}

// EpisodeInfo is one playable free episode in an AcFun album.
type EpisodeInfo struct {
	ItemID int64
	Token  string
	Name   string
	Title  string
	Index  int
}

// DetailInfo is the metadata and free episode list for an AcFun album.
type DetailInfo struct {
	Item     CatalogItem
	Intro    string
	Episodes []EpisodeInfo
}

// StreamVariant is one HLS quality tier returned by AcFun's ksPlayJson.
type StreamVariant struct {
	Label     string
	URL       string
	BackupURL string
	Width     int
	Height    int
	Bandwidth int
}

// PlayInfo holds the resolved HLS streams and request headers for an episode.
type PlayInfo struct {
	Streams []StreamVariant
	Headers map[string]string
}

// New constructs a direct AcFun client.
func New(cfg Config) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	cli := cfg.HTTPClient
	if cli == nil {
		cli = &http.Client{
			Transport: netproxy.NewDirectTransport(netproxy.NewTransport()),
			Timeout:   requestTimeout,
		}
	}
	return &Client{baseURL: base, http: cli}
}

func (c *Client) get(ctx context.Context, pathAndQuery string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+pathAndQuery, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Referer", c.baseURL+"/")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("acfun: HTTP %d for %s", resp.StatusCode, pathAndQuery)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
}

// List fetches one page of AcFun's public /bangumilist catalog.
func (c *Client) List(ctx context.Context, typeID string, page int, filters map[string]string) (ListPage, error) {
	if page < 1 {
		page = 1
	}
	var parts []string
	if t := cleanNumeric(typeID); t != "" {
		parts = append(parts, t)
	}
	for _, key := range []string{"sort", "status", "year"} {
		if v := cleanNumeric(filters[key]); v != "" {
			parts = append(parts, v)
		}
	}
	q := url.Values{}
	if len(parts) > 0 {
		q.Set("filters", strings.Join(parts, ","))
	}
	if page > 1 {
		q.Set("pageNum", strconv.Itoa(page))
	}
	path := "/bangumilist"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, err := c.get(ctx, path)
	if err != nil {
		return ListPage{}, err
	}
	return parseBangumiListHTML(string(raw), page), nil
}

// Search queries AcFun's JSON bangumi/drama search endpoint and keeps free entries.
func (c *Client) Search(ctx context.Context, keyword string, page int) (ListPage, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return ListPage{Page: 1}, nil
	}
	if page < 1 {
		page = 1
	}
	q := url.Values{
		"keyword": {kw},
		"pCursor": {strconv.Itoa(page)},
	}
	raw, err := c.get(ctx, "/rest/pc-direct/search/bgm?"+q.Encode())
	if err != nil {
		return ListPage{}, err
	}
	var doc struct {
		Result   int `json:"result"`
		TotalNum int `json:"totalNum"`
		PageSize int `json:"pageSize"`
		BgmList  []struct {
			BgmID        int64  `json:"bgmId"`
			BgmTitle     string `json:"bgmTitle"`
			EmTitle      string `json:"emTitle"`
			CoverImageV  string `json:"coverImageV"`
			CoverImageH  string `json:"coverImageH"`
			UpdateStatus string `json:"updateStatus"`
			ItemCount    int    `json:"itemCount"`
			PaymentType  *struct {
				Value int    `json:"value"`
				Name  string `json:"name"`
			} `json:"paymentType"`
		} `json:"bgmList"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ListPage{}, fmt.Errorf("acfun: decode search: %w", err)
	}
	if doc.Result != 0 {
		return ListPage{}, fmt.Errorf("acfun: search returned result %d", doc.Result)
	}
	items := make([]CatalogItem, 0, len(doc.BgmList))
	for _, entry := range doc.BgmList {
		if entry.BgmID <= 0 {
			continue
		}
		if entry.PaymentType != nil && entry.PaymentType.Value != 0 {
			continue
		}
		title := strings.TrimSpace(entry.BgmTitle)
		if title == "" {
			title = stripHTMLTags(entry.EmTitle)
		}
		if title == "" {
			continue
		}
		remarks := strings.TrimSpace(entry.UpdateStatus)
		if remarks == "" && entry.ItemCount > 0 {
			remarks = fmt.Sprintf("全%d话", entry.ItemCount)
		}
		items = append(items, CatalogItem{
			ID:      strconv.FormatInt(entry.BgmID, 10),
			Title:   title,
			Cover:   normalizeURL(firstNonEmpty(entry.CoverImageV, entry.CoverImageH)),
			Remarks: remarks,
		})
	}
	pageSize := doc.PageSize
	if pageSize <= 0 {
		pageSize = 30
	}
	hasMore := doc.TotalNum > page*pageSize && len(doc.BgmList) >= pageSize
	return ListPage{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    doc.TotalNum,
		HasMore:  hasMore,
	}, nil
}

// Detail fetches album metadata and all free episodes from /bangumi/aa<id>.
func (c *Client) Detail(ctx context.Context, bgmID string) (*DetailInfo, error) {
	id := normalizeAlbumID(bgmID)
	if id == "" {
		return nil, errors.New("acfun: invalid bangumi id")
	}
	raw, err := c.get(ctx, "/bangumi/aa"+id)
	if err != nil {
		return nil, err
	}
	body := string(raw)
	dataJSON, ok := extractAssignedJSON(body, "window.bangumiData")
	if !ok {
		return nil, errors.New("acfun: missing bangumiData on detail page")
	}
	var bdata struct {
		BangumiID          int64  `json:"bangumiId"`
		BangumiTitle       string `json:"bangumiTitle"`
		BangumiIntro       string `json:"bangumiIntro"`
		AreaName           string `json:"areaName"`
		FirstPlayDate      int64  `json:"firstPlayDate"`
		LastUpdateItemName string `json:"lastUpdateItemName"`
		CoverImgVInfo      *struct {
			ThumbnailImage struct {
				CDNURLs []struct {
					URL string `json:"url"`
				} `json:"cdnUrls"`
			} `json:"thumbnailImage"`
		} `json:"coverImgVInfo"`
		CoverImgHInfo *struct {
			ThumbnailImage struct {
				CDNURLs []struct {
					URL string `json:"url"`
				} `json:"cdnUrls"`
			} `json:"thumbnailImage"`
		} `json:"coverImgHInfo"`
		Image              string `json:"image"`
		BangumiPaymentType *struct {
			Value int `json:"value"`
		} `json:"bangumiPaymentType"`
	}
	if err := json.Unmarshal([]byte(dataJSON), &bdata); err != nil {
		return nil, fmt.Errorf("acfun: decode bangumiData: %w", err)
	}
	if bdata.BangumiPaymentType != nil && bdata.BangumiPaymentType.Value != 0 {
		return nil, errors.New("acfun: 该影片为付费内容，暂不支持播放")
	}
	cover := strings.TrimSpace(bdata.Image)
	if cover == "" && bdata.CoverImgVInfo != nil && len(bdata.CoverImgVInfo.ThumbnailImage.CDNURLs) > 0 {
		cover = bdata.CoverImgVInfo.ThumbnailImage.CDNURLs[0].URL
	}
	if cover == "" && bdata.CoverImgHInfo != nil && len(bdata.CoverImgHInfo.ThumbnailImage.CDNURLs) > 0 {
		cover = bdata.CoverImgHInfo.ThumbnailImage.CDNURLs[0].URL
	}
	year := ""
	if bdata.FirstPlayDate > 0 {
		t := time.UnixMilli(bdata.FirstPlayDate).UTC()
		if y := t.Year(); y >= 1900 && y <= 2100 {
			year = strconv.Itoa(y)
		}
	}

	var episodes []EpisodeInfo
	if listJSON, ok := extractAssignedJSON(body, "window.bangumiList"); ok {
		var blist struct {
			Items []struct {
				ItemID      int64  `json:"itemId"`
				EpisodeName string `json:"episodeName"`
				Title       string `json:"title"`
				PaymentType *struct {
					Value int `json:"value"`
				} `json:"paymentType"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(listJSON), &blist); err == nil {
			for i, ep := range blist.Items {
				if ep.PaymentType != nil && ep.PaymentType.Value != 0 {
					continue
				}
				name := strings.TrimSpace(ep.EpisodeName)
				title := strings.TrimSpace(ep.Title)
				if name == "" {
					name = fmt.Sprintf("第%d集", i+1)
				}
				token := id
				if ep.ItemID > 0 {
					token = fmt.Sprintf("%s_36188_%d", id, ep.ItemID)
				}
				episodes = append(episodes, EpisodeInfo{
					ItemID: ep.ItemID,
					Token:  token,
					Name:   name,
					Title:  title,
					Index:  len(episodes),
				})
			}
		}
	}
	if len(episodes) == 0 {
		episodes = append(episodes, EpisodeInfo{Token: id, Name: "正片", Index: 0})
	}
	remarks := strings.TrimSpace(bdata.LastUpdateItemName)
	if remarks == "" {
		remarks = fmt.Sprintf("全%d集", len(episodes))
	}
	return &DetailInfo{
		Item: CatalogItem{
			ID:      id,
			Title:   strings.TrimSpace(bdata.BangumiTitle),
			Cover:   normalizeURL(cover),
			Remarks: remarks,
			Area:    strings.TrimSpace(bdata.AreaName),
			Year:    year,
		},
		Intro:    strings.TrimSpace(bdata.BangumiIntro),
		Episodes: episodes,
	}, nil
}

// Play resolves all available HLS quality streams for an episode token
// (e.g. "6147910_36188_2204184" or "6147910").
func (c *Client) Play(ctx context.Context, epToken string) (*PlayInfo, error) {
	token := cleanEpisodeToken(epToken)
	if token == "" {
		return nil, errors.New("acfun: invalid episode token")
	}
	raw, err := c.get(ctx, "/bangumi/aa"+token)
	if err != nil {
		return nil, err
	}
	dataJSON, ok := extractAssignedJSON(string(raw), "window.bangumiData")
	if !ok {
		return nil, errors.New("acfun: missing bangumiData on play page")
	}
	var bdata struct {
		CurrentVideoInfo struct {
			KSPlayJSON string `json:"ksPlayJson"`
		} `json:"currentVideoInfo"`
	}
	if err := json.Unmarshal([]byte(dataJSON), &bdata); err != nil {
		return nil, fmt.Errorf("acfun: decode play data: %w", err)
	}
	if strings.TrimSpace(bdata.CurrentVideoInfo.KSPlayJSON) == "" {
		return nil, errors.New("acfun: episode has no playable stream")
	}
	var ks struct {
		AdaptationSet []struct {
			Representation []struct {
				URL          string   `json:"url"`
				BackupURL    []string `json:"backupUrl"`
				QualityLabel string   `json:"qualityLabel"`
				Width        int      `json:"width"`
				Height       int      `json:"height"`
				AvgBitrate   int      `json:"avgBitrate"`
				MaxBitrate   int      `json:"maxBitrate"`
			} `json:"representation"`
		} `json:"adaptationSet"`
	}
	if err := json.Unmarshal([]byte(bdata.CurrentVideoInfo.KSPlayJSON), &ks); err != nil {
		return nil, fmt.Errorf("acfun: decode ksPlayJson: %w", err)
	}
	var variants []StreamVariant
	seenLabel := map[string]bool{}
	for _, set := range ks.AdaptationSet {
		for _, rep := range set.Representation {
			u := strings.TrimSpace(rep.URL)
			if u == "" {
				continue
			}
			label := strings.TrimSpace(rep.QualityLabel)
			if label == "" {
				if rep.Height > 0 {
					label = fmt.Sprintf("%dP", rep.Height)
				} else {
					label = "默认"
				}
			}
			if seenLabel[label] {
				continue
			}
			seenLabel[label] = true
			backup := ""
			if len(rep.BackupURL) > 0 {
				backup = strings.TrimSpace(rep.BackupURL[0])
			}
			bw := rep.MaxBitrate
			if bw <= 0 {
				bw = rep.AvgBitrate
			}
			variants = append(variants, StreamVariant{
				Label:     label,
				URL:       u,
				BackupURL: backup,
				Width:     rep.Width,
				Height:    rep.Height,
				Bandwidth: bw,
			})
		}
	}
	if len(variants) == 0 {
		return nil, errors.New("acfun: no HLS representations found")
	}
	sort.SliceStable(variants, func(i, j int) bool {
		if variants[i].Height != variants[j].Height {
			return variants[i].Height > variants[j].Height
		}
		return variants[i].Bandwidth > variants[j].Bandwidth
	})
	return &PlayInfo{
		Streams: variants,
		Headers: map[string]string{
			"User-Agent": defaultUserAgent,
			"Referer":    c.baseURL + "/",
		},
	}, nil
}

var (
	reTotalCount = regexp.MustCompile(`data-totalcount="(\d+)"`)
	rePageSize   = regexp.MustCompile(`data-pageSize="(\d+)"`)
	reCardBlock  = regexp.MustCompile(`(?s)<li\b[^>]*class="[^"]*\bac-mod-li\b[^"]*"[^>]*data-aid="(\d+)"[^>]*>(.*?)</li>`)
	reImgSrc     = regexp.MustCompile(`<img\b[^>]*src="([^"]+)"`)
	reTitleAttr  = regexp.MustCompile(`class="ac-mod-title"[^>]*title="([^"]+)"`)
	reSpanText   = regexp.MustCompile(`<span>(.*?)</span>`)
	reEmText     = regexp.MustCompile(`<em>(.*?)</em>`)
	reHTMLTag    = regexp.MustCompile(`<[^>]+>`)
)

func parseBangumiListHTML(body string, page int) ListPage {
	total := 0
	if m := reTotalCount.FindStringSubmatch(body); len(m) == 2 {
		total, _ = strconv.Atoi(m[1])
	}
	pageSize := 42
	if m := rePageSize.FindStringSubmatch(body); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); n > 0 && err == nil {
			pageSize = n
		}
	}
	matches := reCardBlock.FindAllStringSubmatch(body, -1)
	items := make([]CatalogItem, 0, len(matches))
	seen := map[string]bool{}
	for _, m := range matches {
		id := m[1]
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		chunk := m[2]
		title := ""
		if tm := reTitleAttr.FindStringSubmatch(chunk); len(tm) == 2 {
			title = strings.TrimSpace(html.UnescapeString(tm[1]))
		}
		if title == "" {
			if sm := reSpanText.FindStringSubmatch(chunk); len(sm) == 2 {
				title = stripHTMLTags(sm[1])
			}
		}
		if title == "" {
			continue
		}
		cover := ""
		if im := reImgSrc.FindStringSubmatch(chunk); len(im) == 2 {
			cover = normalizeURL(html.UnescapeString(im[1]))
		}
		remarks := ""
		if em := reEmText.FindStringSubmatch(chunk); len(em) == 2 {
			remarks = stripHTMLTags(em[1])
		}
		items = append(items, CatalogItem{
			ID:      id,
			Title:   title,
			Cover:   cover,
			Remarks: remarks,
		})
	}
	hasMore := total > page*pageSize && len(items) > 0
	return ListPage{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  hasMore,
	}
}

// extractAssignedJSON locates `varName = { ... }` in HTML/JS and returns the
// balanced JSON object literal.
func extractAssignedJSON(body, varName string) (string, bool) {
	idx := strings.Index(body, varName)
	if idx < 0 {
		return "", false
	}
	rest := body[idx+len(varName):]
	eq := strings.IndexByte(rest, '=')
	if eq < 0 || eq > 16 {
		return "", false
	}
	rest = strings.TrimLeft(rest[eq+1:], " \t\r\n")
	if len(rest) == 0 || rest[0] != '{' {
		return "", false
	}
	depth := 0
	inStr := false
	escaped := false
	for i := 0; i < len(rest); i++ {
		ch := rest[i]
		if inStr {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[:i+1], true
			}
		}
	}
	return "", false
}

func normalizeAlbumID(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "aa")
	if i := strings.IndexByte(s, '_'); i >= 0 {
		s = s[:i]
	}
	return cleanNumeric(s)
}

func cleanNumeric(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return ""
		}
	}
	return s
}

func cleanEpisodeToken(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "aa")
	if s == "" {
		return ""
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch < '0' || ch > '9') && ch != '_' {
			return ""
		}
	}
	return s
}

func stripHTMLTags(raw string) string {
	s := reHTMLTag.ReplaceAllString(raw, "")
	return strings.TrimSpace(html.UnescapeString(s))
}

func normalizeURL(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	return s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
