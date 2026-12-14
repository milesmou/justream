package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"douyin/internal/bili"
	"douyin/internal/dy"
)

// signedBili is a signed-in B站 whose uploader 9 has a space and whose
// posts and follows are recorded.
type signedBili struct {
	fakeBili
	profErr  error
	posted   [][3]int64 // aid, root, parent
	texts    []string
	followed []int64
}

func (f *signedBili) LoggedIn() bool { return true }
func (f *signedBili) PostComment(_ context.Context, aid, root, parent int64, text string) (bili.Comment, error) {
	f.posted = append(f.posted, [3]int64{aid, root, parent})
	f.texts = append(f.texts, text)
	return bili.Comment{RPID: 99, Author: "我", Content: text}, nil
}
func (f *signedBili) SpaceProfile(context.Context, int64) (bili.SpaceProfile, error) {
	if f.profErr != nil {
		return bili.SpaceProfile{}, f.profErr
	}
	return bili.SpaceProfile{MID: 9, Name: "UP", Avatar: "//i0.hdslb.com/face.jpg", Sign: "签名", Fans: 1200, Likes: 3400, ArchiveCount: 21, IsFollowing: true}, nil
}
func (f *signedBili) SpaceVideos(_ context.Context, mid int64, page int, _, _ string) ([]bili.Video, bool, bool, error) {
	v := bili.Video{AID: int64(page), BVID: fakeBV, Title: "投稿", Owner: bili.Author{MID: mid, Name: "UP", Avatar: "//i0.hdslb.com/face.jpg"}}
	return []bili.Video{v}, page < 2, false, nil
}
func (f *signedBili) FollowAuthor(_ context.Context, mid int64, _ bool) error {
	f.followed = append(f.followed, mid)
	return nil
}

func TestPostCommentRoute(t *testing.T) {
	fake := &signedBili{}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fake })
	c := startCore(t, Config{})

	var page CommentPage
	call(t, c, "GET", "/api/v1/modes/bili/comments?id="+fakeBV, nil, &page)
	if !page.CanPost {
		t.Fatal("bili comments do not offer posting")
	}
	var got Comment
	req := CommentPostRequest{ID: fakeBV, Text: "  说得好 ", ReplyID: "71"}
	if code := call(t, c, "POST", "/api/v1/modes/bili/comments", req, &got); code != http.StatusOK {
		t.Fatalf("post HTTP %d", code)
	}
	if got.ID != "99" || got.Text != "说得好" || len(fake.posted) != 1 || fake.posted[0] != [3]int64{7, 71, 71} || fake.texts[0] != "说得好" {
		t.Fatalf("posted %+v as %+v (%q)", got, fake.posted, fake.texts)
	}
	call(t, c, "POST", "/api/v1/modes/bili/comments", CommentPostRequest{ID: fakeBV, Text: "回复", ReplyID: "71", ReplyToReplyID: "72"}, &got)
	if fake.posted[1] != [3]int64{7, 71, 72} {
		t.Fatalf("reply to reply posted as %+v", fake.posted[1])
	}

	var env struct{ Error Error }
	if code := call(t, c, "POST", "/api/v1/modes/bili/comments", CommentPostRequest{ID: fakeBV, Text: "  "}, &env); code != http.StatusBadRequest {
		t.Fatalf("blank text: HTTP %d %+v", code, env)
	}
	if code := call(t, c, "POST", "/api/v1/modes/renren/comments", CommentPostRequest{ID: "x", Text: "hi"}, &env); code != http.StatusNotImplemented || env.Error.Code != "unsupported" {
		t.Fatalf("renren post: HTTP %d %+v", code, env)
	}
}

func TestDouyinPostComment(t *testing.T) {
	api := &fakeDYAPI{}
	m := newTestDYMode(t, api, true)
	got, err := m.PostComment(t.Context(), CommentPostRequest{ID: "v1", Text: "好看", ReplyID: "c1", ReplyToReplyID: "r2"})
	if err != nil {
		t.Fatal(err)
	}
	want := dy.PublishCommentReq{VideoID: "v1", Text: "好看", ReplyID: "c1", ReplyToReplyID: "r2"}
	if got.ID != "c-new" || got.Text != "好看" || len(api.published) != 1 || api.published[0].VideoID != want.VideoID ||
		api.published[0].ReplyID != want.ReplyID || api.published[0].ReplyToReplyID != want.ReplyToReplyID {
		t.Fatalf("got %+v, published %+v", got, api.published)
	}
	if _, err := newTestDYMode(t, api, false).PostComment(t.Context(), CommentPostRequest{ID: "v1", Text: "x"}); asError(err).Action != ActionLogin {
		t.Fatalf("signed out: %v", err)
	}
}

func TestBiliAuthorFeed(t *testing.T) {
	fake := &signedBili{}
	swap(t, &newBiliService, func(bili.Config) tvBiliService { return fake })
	c := startCore(t, Config{})

	var p1 FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/bili/feed?channel="+url.QueryEscape("author:9"), nil, &p1); code != http.StatusOK {
		t.Fatalf("HTTP %d", code)
	}
	h := p1.Hero
	if h == nil || h.ID != "author:9" || h.AuthorID != "9" || h.Title != "UP" || h.Aspect != Aspect1x1 || h.Source != ModeBili {
		t.Fatalf("hero = %+v", h)
	}
	x := h.Extra
	if x["followed"] != true || x["signature"] != "签名" || x["followers"] != float64(1200) || x["likes"] != float64(3400) || x["worksCount"] != float64(21) || x["works"] != float64(21) {
		t.Fatalf("hero extra = %+v", x)
	}
	if len(p1.Items) != 1 || !p1.HasMore || p1.NextCursor != "2" {
		t.Fatalf("page 1 = %+v", p1)
	}
	var p2 FeedPage
	call(t, c, "GET", "/api/v1/modes/bili/feed?channel="+url.QueryEscape("author:9")+"&cursor=2", nil, &p2)
	if p2.Hero != nil || len(p2.Items) != 1 || p2.HasMore {
		t.Fatalf("page 2 = %+v", p2)
	}

	// The space card failing leaves the uploader's videos and name.
	fake.profErr = errors.New("-352")
	var p3 FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/bili/feed?channel="+url.QueryEscape("author:9"), nil, &p3); code != http.StatusOK || p3.Hero == nil || p3.Hero.Title != "UP" || len(p3.Items) != 1 {
		t.Fatalf("profile down: HTTP %d %+v", code, p3)
	}

	var act PlayActions
	if code := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeBili, AuthorID: "9", Action: "follow", On: true}, &act); code != http.StatusOK || !act.Followed || len(fake.followed) != 1 || fake.followed[0] != 9 {
		t.Fatalf("follow from creator page: HTTP %d %+v %v", code, act, fake.followed)
	}
}

// Douyin's creator hero carries the stat names the iOS app reads beside
// the ones Android reads.
func TestDouyinAuthorHeroStats(t *testing.T) {
	api := &fakeDYAPI{
		profiles:  map[string]dy.User{"sec-u1": {ID: "sec-u1", UID: "2001", Name: "猫奴", Followers: 5000, Liked: 800, Works: 12}},
		postPages: map[string][][]dy.Video{"sec-u1": {makeDYVideos("u", 1, 2)}},
	}
	m := newTestDYMode(t, api, true)
	p, err := m.Feed(t.Context(), FeedQuery{Channel: "author:sec-u1"})
	if err != nil {
		t.Fatal(err)
	}
	x := p.Hero.Extra
	if x["likes"] != int64(800) || x["liked"] != int64(800) || x["worksCount"] != int64(12) || x["works"] != int64(12) {
		t.Fatalf("hero extra = %+v", x)
	}
}
