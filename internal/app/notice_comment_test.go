package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

type noticeReplyWeb struct{ dy.Web }

func (noticeReplyWeb) Cookies() ([]dy.Cookie, error) { return nil, nil }
func (noticeReplyWeb) Eval(_ context.Context, js string) ([]byte, error) {
	if !strings.Contains(js, "/comment/list/reply/") || !strings.Contains(js, "comment_id=99") {
		return nil, fmt.Errorf("unexpected reply query")
	}
	if strings.Contains(js, "insert_ids=101") {
		return json.Marshal(map[string]any{"http": 200, "text": `{"status_code":0,"comments":[{"cid":"100"}],"cursor":20,"has_more":1}`})
	}
	if !strings.Contains(js, "cursor=20") {
		return nil, fmt.Errorf("unexpected reply cursor")
	}
	return json.Marshal(map[string]any{"http": 200, "text": `{"status_code":0,"comments":[{"cid":"1"},{"cid":"2"},{"cid":"3"},{"cid":"4"},{"cid":"5"},{"cid":"101","text":"回复内容","user":{"nickname":"目标回复","sec_uid":"a"}}]}`})
}

func TestNoticeCommentJump(t *testing.T) {
	for _, tc := range []struct{ name, id, root, label string }{
		{"comment", "99", "", "目标楼主"},
		{"reply", "101", "99", "目标回复"},
		{"missing", "77", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/aweme/v1/web/aweme/detail/":
					fmt.Fprint(w, `{"status_code":0,"aweme_detail":{"aweme_id":"88","video":{"play_addr":{"url_list":["https://x/aweme/v1/play/?id=88"]}}}}`)
				case "/aweme/v1/web/comment/list/":
					q := r.URL.Query()
					if q.Get("aweme_id") != "88" || q.Get("insert_ids") != onOff(tc.root != "", tc.root, tc.id) {
						t.Errorf("comment query: aweme_id=%s insert_ids=%s", q.Get("aweme_id"), q.Get("insert_ids"))
					}
					fmt.Fprint(w, `{"status_code":0,"comments":[`)
					for i := range 18 {
						fmt.Fprintf(w, `{"cid":"c%d","text":"同样内容","reply_comment_total":3},`, i)
					}
					fmt.Fprint(w, `{"cid":"99","text":"同样内容","reply_comment_total":1000,"user":{"nickname":"目标楼主","sec_uid":"b"}}]}`)
				default:
					fmt.Fprint(w, `{"status_code":0}`)
				}
			})
			client.SetWeb(noticeReplyWeb{})
			client.KeepReplyPage()
			a := withRoots(&app{c: client, pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
			a.notes = &notes{done: true, items: []dy.Notice{
				{Kind: dy.NoticeComment, VideoID: "88", CommentID: tc.id, RootCommentID: tc.root},
				{Kind: dy.NoticeLike, VideoID: "89"},
			}}
			tt := newTester(a)
			if !tt.HasText("查看视频") {
				t.Fatal("missing video button for like")
			}
			if err := tt.Click("查看评论"); err != nil {
				t.Fatal(err)
			}
			a.quitting = true // suppress media preparation during a.open
			drain(t, a, func() bool { return a.sheet != nil && !a.sheet.fetching || a.toast != "" })
			a.quitting = false
			sh := a.sheet
			if sh == nil || a.notes != nil || a.cur().list[0].v.ID != "88" || sh.tab != sheetTabComments || sh.msg != "" {
				t.Fatalf("notice did not open comments: %v, %q", sh, a.toast)
			}
			tt.Frame()
			drain(t, a, func() bool {
				tt.Frame()
				return sh.focus == nil || !sh.focus.until.IsZero()
			})
			tt.Advance(300 * time.Millisecond)
			if tc.label == "" {
				if sh.focus != nil || !tt.HasText("未找到这条评论") {
					t.Fatalf("missing target: %v", tt.Texts())
				}
				return
			}
			rect, ok := tt.Find(tc.label)
			if !ok || rect.Y < 0 || rect.Y+rect.H > 760 {
				t.Fatalf("target not visible: %v, %v", rect, tt.Texts())
			}
			tt.Advance(1600 * time.Millisecond)
			if sh.commentHighlight(tc.id) == (ui.Color{}) || sh.commentHighlight("c1") != (ui.Color{}) {
				t.Fatal("only the target should be highlighted at 1.9 s")
			}
			x, y := int(rect.X)-5, int(rect.Y+rect.H/2) // gap beside the author's name
			highlight := tt.Image().RGBAAt(x, y)
			tt.Advance(200 * time.Millisecond)
			if tt.Image().RGBAAt(x, y) == highlight || sh.commentHighlight(tc.id) != (ui.Color{}) {
				t.Fatal("highlight still on at 2.1 s")
			}
		})
	}
}
