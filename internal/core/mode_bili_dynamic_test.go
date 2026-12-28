package core

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"douyin/internal/bili"
)

type fakeBiliDynamic struct {
	bili.CollectionService
	mu      sync.Mutex
	queries []bili.DynamicQuery
}

func (f *fakeBiliDynamic) LoggedIn() bool { return true }
func (f *fakeBiliDynamic) CurrentAccount() bili.Account {
	return bili.Account{MID: 77, Name: "测试号"}
}
func (f *fakeBiliDynamic) MediaClient() *http.Client { return nil }
func (f *fakeBiliDynamic) DanmakuSegment(context.Context, int64, int) ([]bili.Danmaku, error) {
	return nil, nil
}

func (f *fakeBiliDynamic) DynamicVideos(_ context.Context, q bili.DynamicQuery) (bili.DynamicPage, error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()

	video := bili.Video{
		AID:      500,
		BVID:     "BV1dyn000001",
		Title:    "动态新片",
		Cover:    "https://i0.hdslb.com/v1.jpg",
		Duration: 120 * time.Second,
		PubDate:  time.Unix(1735000000, 0),
		Owner:    bili.Author{MID: 99, Name: "影视飓风", Avatar: "https://i0.hdslb.com/up.jpg"},
		Stat:     bili.Stat{View: 152000},
	}
	fwdVideo := bili.Video{
		AID:      600,
		BVID:     "BV1orig00001",
		Title:    "被转发的视频",
		Cover:    "https://i0.hdslb.com/v2.jpg",
		Duration: 60 * time.Second,
		PubText:  "1小时前",
		TName:    "转发",
		Owner:    bili.Author{MID: 7, Name: "转发君"},
	}
	textOnly := bili.Video{
		Title:   "纯文字动态测试",
		Link:    "https://t.bilibili.com/201",
		Dynamic: &bili.DynamicPost{ID: "201", Kind: "word", Text: "纯文字"},
	}
	return bili.DynamicPage{
		Items:      []bili.Video{video, fwdVideo, textOnly, {EPID: 1002, Title: "第2话", TName: "国创"}},
		NextOffset: "off_video_2",
		HasMore:    true,
	}, nil
}

func TestBiliDynamicReturnsOnlyPlayableVideos(t *testing.T) {
	fake := &fakeBiliDynamic{}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fake })
	c := startCore(t, Config{})

	var page FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/bili/feed?channel=dynamic&cursor=off_1", nil, &page); code != http.StatusOK {
		t.Fatalf("GET dynamic: HTTP %d", code)
	}
	if !page.HasMore || page.NextCursor != "off_video_2" {
		t.Fatalf("pagination = cursor=%q hasMore=%v", page.NextCursor, page.HasMore)
	}
	if len(page.Items) != 3 {
		t.Fatalf("want 3 playable items, got %d: %+v", len(page.Items), page.Items)
	}
	if page.Items[0].ID != "BV1dyn000001" || page.Items[1].ID != "BV1orig00001" || page.Items[1].Badge != "转发" {
		t.Fatalf("items = %+v", page.Items[:2])
	}
	if ep := page.Items[2]; ep.ID != "ep1002" || ep.Ref != 1002 || ep.Badge != "国创" {
		t.Fatalf("episode target = %+v", ep)
	}

	fake.mu.Lock()
	qs := append([]bili.DynamicQuery(nil), fake.queries...)
	fake.mu.Unlock()
	if len(qs) != 1 || qs[0].All || qs[0].IncludeText || qs[0].Offset != "off_1" {
		t.Fatalf("queries = %+v", qs)
	}
}
