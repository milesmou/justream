package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/dy"
)

type biliPostState struct {
	scroll  ui.ScrollState
	panel   biliCommentPanel
	article ui.ListState
	body    bili.PostBody
}

func newBiliPostPanel(v bili.Video) biliCommentPanel {
	f := newBiliCommentFeed(v.Dynamic.CommentOID)
	f.commentType = v.Dynamic.CommentType
	return biliCommentPanel{biliCommentComposer: &biliCommentComposer{}, comments: f, ownerMID: v.Owner.MID}
}

func (b *biliApp) hasCommentPanel(panel biliCommentPanel) bool {
	if panel.player != nil {
		return b.ownsPlayer(panel.player) && panel.player.comments == panel.comments
	}
	for _, page := range b.stack {
		if page.post != nil && page.post.panel.comments == panel.comments {
			return true
		}
	}
	return false
}

func (a *app) biliOpenDynamicPost(v bili.Video) {
	b := a.bili
	post := &biliPostState{panel: newBiliPostPanel(v)}
	b.stack = append(b.stack, &biliPage{kind: biliPageDynamic, title: "动态详情", video: v, post: post})
	a.biliLoadComments(post.panel.comments, false)
	svc, ok := b.svc.(bili.PostBodyService)
	ref := v.Dynamic.BodyRef
	if !ok || ref == (bili.PostRef{}) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliRequestTimeout)
		defer cancel()
		body, err := svc.PostBody(ctx, ref)
		if err != nil {
			return
		}
		a.post(func() {
			if a.bili == b && b.hasCommentPanel(post.panel) {
				post.body = body
			}
		})
	}()
}

func (a *app) biliDynamicPostView(c *ui.Context, b *biliApp, page *biliPage) {
	v, state := page.video, page.post
	p := v.Dynamic
	winW, _ := a.roomSize(c)
	inset, pad := biliPageInset(winW), float32(20)
	if winW < 900 {
		inset, pad = 8, 12
	}
	avail := winW - a.pageLeft() - 2*inset
	right := min(float32(440), max(float32(298), avail*0.37), avail*0.52)
	ui.Row(c.Key("bili-post:"+p.ID)).Grow(1).MinHeight(0).Padding(10, inset, 14, inset).Gap(12).AlignItems(ui.Stretch).Children(func() {
		header := func() {
			when := v.PubText
			if !v.PubDate.IsZero() {
				when = v.PubDate.Local().Format("2006-01-02 15:04")
			}
			a.biliPostAuthor(c, b, v.Owner, when)
			if topic := strings.Trim(p.Topic, "# "); topic != "" {
				ui.Text(c, rawStr("#"+topic+"#")).FontSize(14).FontWeight(600).TextColor(pal.accent).Selectable()
			}
		}
		if len(state.body.Blocks) > 0 {
			ui.Column(c.Key("post-article")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Radius(10).Background(pal.raised).Children(func() {
				ui.List(c.Key("article"), &state.article, 1+len(state.body.Blocks), func(row int) {
					ui.Column(c.Key(row)).Padding(7, pad).AlignItems(ui.Stretch).Gap(12).Children(func() {
						if row == 0 {
							header()
							title := p.Title
							if p.Kind == "forward" {
								biliPostText(c, "", p.ForwardText)
								ui.Column(c.Key("original")).Children(func() { a.biliPostAuthor(c, b, p.OrigAuthor, "") })
								title = p.OrigTitle
							}
							biliPostText(c, biliFirstNonEmpty(state.body.Title, title), "")
							return
						}
						a.biliArticleBlock(c, b, state.body, row-1)
					})
				}).Grow(1)
			})
		} else {
			ui.Scroll(c.Key("post-body")).Grow(1).Basis(0).MinWidth(0).TrackScroll(&state.scroll).AlignItems(ui.Stretch).
				Padding(pad).Gap(14).Radius(10).Background(pal.raised).Children(func() {
				header()
				biliPostText(c, p.Title, biliFirstNonEmpty(p.ForwardText, p.Text))
				a.biliPostPictures(c, b, p.Pictures)
				if p.Kind == "forward" && (p.OrigBVID != "" || p.OrigText != "" || p.OrigTitle != "" || len(p.OrigPictures) > 0) {
					ui.Column(c.Key("post-original")).Padding(12).Gap(10).Radius(8).Background(pal.well).Children(func() {
						a.biliPostAuthor(c, b, p.OrigAuthor, "")
						if p.OrigBVID != "" {
							a.biliPostVideo(c, b, p)
						} else {
							biliPostText(c, p.OrigTitle, p.OrigText)
							a.biliPostPictures(c, b, p.OrigPictures)
						}
					})
				}
			})
		}
		ui.Column(c.Key("post-comments")).Width(right).MinHeight(0).Radius(10).Background(pal.raised).Children(func() {
			ui.Row(c).Height(42).PaddingX(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("评论")).FontSize(16).FontWeight(600).TextColor(pal.strong)
				ui.Spacer(c)
				if v.Link != "" {
					btn := ui.ButtonBase(c.Key("post-browser")).Height(28).Center().FocusRing(false).Label(tl("浏览器打开"))
					btn.Children(func() {
						ui.Text(c, tl("浏览器打开")).FontSize(12).TextColor(onOff(btn.Hovered(), pal.accent, pal.muted)).SingleLine()
					})
					if btn.Clicked() {
						c.OpenURL(v.Link)
					}
				}
			})
			if f := state.panel.comments; f.oid <= 0 || f.commentType <= 0 {
				ui.Text(c, tl("动态评论暂不可用")).Margin(10, 16).FontSize(13).TextColor(pal.muted)
				return
			}
			a.biliCommentsDrawerBody(c, b, state.panel)
		})
	})
}

func (a *app) biliArticleBlock(c *ui.Context, b *biliApp, body bili.PostBody, index int) {
	block := body.Blocks[index]
	if block.Kind == "image" {
		i := block.ImageIndex
		bmp := b.img.getSized(body.Images[i], 1280)
		ratio := block.Ratio
		if ratio <= 0 && bmp != nil {
			w, h := bmp.Size()
			if h > 0 {
				ratio = float32(w) / float32(h)
			}
		}
		if ratio <= 0 {
			ratio = 1
		}
		btn := ui.ButtonBase(c.Key("inline")).AspectRatio(ratio).Radius(6).Clip().Background(pal.well).Label(fmt.Sprintf("%s %d", tl("查看原图"), i+1))
		btn.Children(func() {
			if bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain)
			}
		})
		if btn.Clicked() {
			a.biliViewPostImage(b, body.Images, i)
		}
		return
	}
	var text strings.Builder
	segments := make([]bili.CommentSegment, 0, len(block.Runs))
	for _, run := range block.Runs {
		text.WriteString(run.Text)
		segments = append(segments, bili.CommentSegment{Kind: onOff(run.URL != "", bili.SegmentURL, bili.SegmentText), Text: run.Text, URL: run.URL})
	}
	paragraph := a.biliCommentRuns(c, b, bili.Comment{RPID: int64(index), Content: text.String(), Segments: segments}, onOff(block.Kind == "heading", float32(18), float32(15)), 0).LineHeight(1.65)
	switch block.Kind {
	case "heading":
		paragraph.FontWeight(700).TextColor(pal.strong)
	case "quote":
		paragraph.Padding(12).Radius(6).Background(pal.well).TextColor(pal.muted)
	}
}

func (a *app) biliPostVideo(c *ui.Context, b *biliApp, p *bili.DynamicPost) {
	title := biliFirstNonEmpty(p.OrigTitle, p.OrigBVID)
	btn := ui.ButtonBase(c.Key("post-video")).Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(8).FocusRing(false).Label(rawStr(title))
	btn.Children(func() {
		ui.Box(c).AspectRatio(16.0 / 9).Radius(6).Clip().Background(pal.bg).Center().Children(func() {
			if bmp := b.img.getSized(bili.ResizeImageURL(p.OrigCover, 960, 540), 960); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			}
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
				ui.Box(c).Size(42, 42).Radius(21).Center().Background(ui.RGBA(0, 0, 0, 0.5)).Children(func() {
					ui.Icon(c, iconPlay).Size(18, 18).TextColor(white)
				})
			})
		})
		ui.Text(c, rawStr(title)).FontSize(15).FontWeight(600).TextColor(onOff(btn.Hovered(), pal.accent, pal.strong))
	})
	if btn.Clicked() {
		a.biliOpenVideo(bili.Video{BVID: p.OrigBVID, Title: title, Cover: p.OrigCover, Owner: p.OrigAuthor})
	}
}

func (a *app) biliPostAuthor(c *ui.Context, b *biliApp, author bili.Author, when string) {
	name := biliFirstNonEmpty(author.Name, tl("UP主"))
	btn := ui.ButtonBase(c.Key("post-author")).Row().Gap(10).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(name))
	btn.Children(func() {
		a.biliAvatar(c, b, author.Avatar, name, 38)
		ui.Column(c).Gap(3).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, rawStr(name)).FontSize(15).FontWeight(600).TextColor(onOff(btn.Hovered(), pal.accent, pal.strong)).SingleLine()
			if when != "" {
				ui.Text(c, tl(when)).FontSize(12).TextColor(pal.muted).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.biliOpenSpace(author.MID, author.Name, author.Avatar)
	}
}

func biliPostText(c *ui.Context, title, text string) {
	if title != "" {
		ui.Text(c, rawStr(title)).FontSize(19).FontWeight(700).LineHeight(1.4).TextColor(pal.strong).Selectable()
	}
	if text != "" && text != title {
		ui.Text(c, rawStr(text)).FontSize(15).LineHeight(1.65).TextColor(pal.text).Selectable()
	}
}

func (a *app) biliViewPostImage(b *biliApp, urls []string, i int) {
	pics := make([]dy.CommentPic, len(urls))
	for j, url := range urls {
		pics[j].Origin = url
	}
	a.openPicViewer(b.img, pics, i)
	a.picViewer.label = "查看原图"
	a.picViewer.saveTitle = "保存图片"
	a.picViewer.saveBase = "photo"
	a.picViewer.fullEdge = photoEdge
}

func (a *app) biliPostPictures(c *ui.Context, b *biliApp, urls []string) {
	if len(urls) == 0 {
		return
	}
	cols := min(len(urls), 3)
	if len(urls) == 4 {
		cols = 2
	}
	ui.Column(c.Key("post-pics")).Gap(6).Children(func() {
		for start := 0; start < len(urls); start += cols {
			ui.Row(c.Key(start)).Gap(6).Children(func() {
				for i := start; i < start+cols; i++ {
					if i >= len(urls) {
						ui.Box(c).Grow(1).Basis(0)
						continue
					}
					u := urls[i]
					ratio := float32(1)
					var bmp *ui.Bitmap
					if cols == 1 {
						bmp = b.img.getKeyed("@full:"+u, u, photoEdge)
						if bmp != nil {
							w, h := bmp.Size()
							if w > 0 && h > 0 {
								ratio = float32(w) / float32(h)
							}
						}
					} else {
						bmp = b.img.getSized(bili.ResizeImageURL(u, 600, 600), 600)
					}
					btn := ui.ButtonBase(c.Key(i)).Grow(1).Basis(0).MinWidth(0).AspectRatio(ratio).Radius(7).Clip().Background(pal.well).FocusRing(false).Label(fmt.Sprintf("%s %d", tl("查看原图"), i+1))
					btn.Children(func() {
						if bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
						}
					})
					if btn.Clicked() {
						a.biliViewPostImage(b, urls, i)
					}
				}
			})
		}
	})
}
