package app

import (
	"cmp"
	"context"
	"encoding/json"

	"fmt"

	"log"

	"os"
	"path/filepath"
	"runtime"
	"slices"

	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type dyDownloadJob struct {
	Platform       string // platformHongguo or platformBili: whose client fetches it
	ID             string // the 红果 episode's or Bilibili item's ID
	Series         string // a 红果 episode's series (hg_download.go)
	Author         string // the Bilibili author or the 红果 series' title
	Title          string
	Album          bool
	Dst            string // the file, or a 图文 post's folder
	CoverURL       string `json:"coverUrl,omitempty"`       // video or season cover URL (#473)
	CoverDst       string `json:"coverDst,omitempty"`       // target path for poster.jpg or <basename>.jpg
	ParentCoverURL string `json:"parentCoverUrl,omitempty"` // whole-series cover URL for multi-season drama
	ParentCoverDst string `json:"parentCoverDst,omitempty"` // target path for <系列名>/poster.jpg
	BVID           string `json:"bvid,omitempty"`           // Bili BVID hint for PGC subtitle lookup
	Group          string `json:"group,omitempty"`          // batch group key (e.g. whole-series download)
	Completed      bool
	Error          string

	cancel context.CancelFunc
	status string
	batch  bool // 下载全部's, saved one after another
	queued bool // a batch's, waiting its turn

	quality string // a 红果 episode's definition, "" for 智能
	toasts  bool   // a 红果 episode saved alone, whose toasts tell how it goes
}

type dyDownloads struct {
	stepping bool
	gap      time.Duration
	jobs     []*dyDownloadJob
	open     bool
	file     string // "" without a settings file, as in tests

	pickingDir bool // 更改目录's folder picker is open (#366)

	saveCover          bool            // persisted: 下载时保存封面 (#473)
	saveDanmakuSub     bool            // persisted: 下载时保存字幕与弹幕 (#473)
	danmakuFormat      string          // persisted: 弹幕保存格式 "", "both", "ass", "xml" (#473)
	convertingASS      bool            // batch XML -> ASS conversion running in background (#473)
	hgDetailPickSeries string          // 红果 detail page single-episode download pick mode
	hgWholeLoading     map[string]bool // 红果 seriesIDs currently resolving multi-season episodes
}

// hasActiveDownloads reports whether any download job is currently running or
// queued across Hongguo/Bili (#479).
func (a *app) hasActiveDownloads() bool {
	for _, j := range a.dl.jobs {
		if j.cancel != nil || j.queued {
			return true
		}
	}
	return false
}

// openDownloadsList opens the download manager dialog for the current mode (#479).
func (a *app) openDownloadsList() {
	a.dl.open = true
}

// playDownloadedFile plays a completed downloaded video inside MyDouyin's
func (a *app) playDownloadedFile(j *dyDownloadJob) {
	if j == nil || j.Album {
		return
	}
	if !onDiskFile(j.Dst) {
		a.toast = "本地文件不存在，可能已被移动或删除"
		return
	}

	a.biliPlayDownloadedJob(j)
}
func (a *app) downloadSidecarOpts() downloadSidecarOpts {
	return downloadSidecarOpts{
		SaveCover:      a.dl.saveCover,
		SaveDanmakuSub: a.dl.saveDanmakuSub,
		DanmakuFormat:  normalizeDanmakuFormat(a.dl.danmakuFormat),
	}
}

// startBatchConvertDanmakuASS converts existing .xml danmaku files under the
// current download directory into .ass files in a background goroutine (#473).
func (a *app) startBatchConvertDanmakuASS() {
	if a.dl.convertingASS {
		return
	}
	a.dl.convertingASS = true
	go func() {
		dir, err := downloadsDir()
		var converted, skipped int
		if err == nil {
			converted, skipped, err = convertDirDanmakuXMLToASS(dir)
		}
		a.post(func() {
			a.dl.convertingASS = false
			switch {
			case err != nil && converted == 0:
				a.toast = fmt.Sprintf("弹幕转换失败：%s", err.Error())
			case converted > 0 && skipped > 0:
				a.toast = fmt.Sprintf("已将 %d 个 XML 弹幕转换为 ASS（跳过 %d 个已存在）", converted, skipped)
			case converted > 0:
				a.toast = fmt.Sprintf("已将 %d 个 XML 弹幕转换为 ASS", converted)
			case skipped > 0:
				a.toast = fmt.Sprintf("当前下载目录的 %d 个 XML 弹幕均已有对应 ASS", skipped)
			default:
				a.toast = "当前下载目录没有待转换的 XML 弹幕"
			}
		})
	}()
}

func (a *app) loadDyDownloads() {
	d := &a.dl
	if a.settingsFile == "" {
		return
	}
	d.file = filepath.Join(filepath.Dir(a.settingsFile), "douyin-downloads.json")
	raw, err := os.ReadFile(d.file)
	if err != nil {
		return
	}
	var jobs []*dyDownloadJob
	if err := json.Unmarshal(raw, &jobs); err != nil {
		log.Printf("douyin: read download history: %v", err)
		return
	}
	for _, j := range jobs {
		if j != nil && j.ID != "" && filepath.IsAbs(j.Dst) && (j.Platform == platformHongguo || j.Platform == platformBili) {
			d.jobs = append(d.jobs, j)
		}
	}
}

func (a *app) persistDownloads() {
	d := &a.dl
	if d.file == "" {
		return
	}
	raw, err := json.Marshal(d.jobs)
	if err == nil {
		err = writeFileAtomic(filepath.Dir(d.file), d.file, raw)
	}
	if err != nil {
		a.toast = "无法保存下载任务：" + err.Error()
	}
}

func (d *dyDownloads) find(platform, id string) *dyDownloadJob {
	i := slices.IndexFunc(d.jobs, func(j *dyDownloadJob) bool { return j.Platform == platform && j.ID == id })
	if i < 0 {
		return nil
	}
	return d.jobs[i]
}

func (a *app) runDownload(j *dyDownloadJob) {
	if j.Platform == platformHongguo {
		a.hgRunDownload(j)
		return
	}
	if j.Platform == platformBili {
		a.biliRunDownload(j)
		return
	}
}
func (j *dyDownloadJob) state() string {
	switch {
	case j.cancel != nil:
		return j.status
	case j.queued:
		return "等待中"
	case j.Completed:
		return "已完成"
	case j.Error != "":
		return "下载失败：" + j.Error
	}
	return "已中断"
}

var revealLabel = onOff(runtime.GOOS == "darwin", "在访达中显示", "在资源管理器中显示")

// downloadsDialog is 下载列表: the jobs, the latest first, each to cancel,
// retry or show in its folder.
func (a *app) downloadsDialog(c *ui.Context) {
	d := &a.dl
	if !d.open {
		return
	}
	w, h := c.Size()
	ui.DialogBase(c.Key("dy-downloads"), &d.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(min(660, w-32)).Height(min(540, h-32)).Radius(16).Padding(20).Gap(10).Background(pal.popover).Label(tl("下载"))
		ui.Row(c.Key("dy-downloads-head")).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("下载")).FontSize(17).FontWeight(700).TextColor(pal.strong).Grow(1)
			active := func(j *dyDownloadJob) bool { return j.cancel != nil || j.queued }
			if (slices.ContainsFunc(d.jobs, active)) && ui.Button(c.Key("dy-downloads-stop"), tl("全部取消")).Clicked() {
				for _, j := range d.jobs {
					if j.cancel != nil {
						j.cancel()
					}
				}
			}
			if slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return !active(j) }) &&
				ui.Button(c.Key("dy-downloads-clear"), tl("清除记录")).Clicked() {
				d.jobs = slices.DeleteFunc(d.jobs, func(j *dyDownloadJob) bool { return !active(j) })
				a.persistDownloads()
			}
			if iconButton(c.Key("dy-downloads-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
				d.open = false
			}
		})
		ui.Row(c.Key("dy-downloads-dir")).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl(fmt.Sprintf("保存到 %s", shownDownloadDir()))).TextColor(pal.muted).FontSize(12.5).SingleLine().Grow(1).MinWidth(0)
			if ui.Button(c.Key("dy-downloads-dir-pick"), tl("更改目录")).Disabled(d.pickingDir).Clicked() {
				a.pickDownloadDir()
			}
		})
		if len(d.jobs) == 0 {
			ui.Text(c, tl("还没有下载任务")).TextColor(pal.muted)
		}
		ui.Scroll(c.Key("dy-downloads-list")).Grow(1).MinHeight(0).Children(func() {
			for i := len(d.jobs) - 1; i >= 0; i-- {
				j := d.jobs[i]
				key := j.Platform + ":" + j.ID
				ui.Row(c.Key(key)).Gap(10).Padding(10, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c.Key("info")).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, tl(cmp.Or(j.Title, j.Author, j.ID))).TextColor(pal.strong).SingleLine()
						ui.Text(c, tl(filepath.Base(j.Dst))).TextColor(pal.muted).FontSize(12).SingleLine()
						ui.Text(c, tl(j.state())).TextColor(pal.muted).FontSize(12).MaxLines(2)
					})
					switch {
					case j.cancel != nil:
						if ui.Button(c.Key(key+":cancel"), tl("取消")).Clicked() {
							j.cancel()
						}
					case j.queued:
						if ui.Button(c.Key(key+":cancel"), tl("取消")).Clicked() {
							j.queued = false
							a.persistDownloads()
						}
					case j.Completed:
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							if !j.Album && onDiskFile(j.Dst) && ui.Button(c.Key(key+":play"), tl("播放")).Clicked() {
								a.playDownloadedFile(j)
							}
							if ui.Button(c.Key(key+":reveal"), tl(revealLabel)).Clicked() {
								mygo.Shell.ShowItemInFolder(j.Dst)
							}
						})
					default:
						if ui.Button(c.Key(key+":retry"), tl("重试")).Clicked() {
							j.batch = false
							a.runDownload(j)
						}
					}
				})
			}
		})
	})
}

const batchGap = 1500 * time.Millisecond

func (a *app) pumpBatch() {
	d := &a.dl
	saving := slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return j.batch && j.cancel != nil })
	waiting := slices.ContainsFunc(d.jobs, func(j *dyDownloadJob) bool { return j.queued })
	if d.stepping || saving || !waiting {
		return
	}
	d.stepping = true
	gap := cmp.Or(d.gap, batchGap)
	go func() {
		time.Sleep(gap)
		a.post(func() {
			d.stepping = false
			a.batchStep()
		})
	}()
}

func (a *app) batchStep() {
	d := &a.dl
	if i := slices.IndexFunc(d.jobs, func(j *dyDownloadJob) bool { return j.queued }); i >= 0 {
		a.runDownload(d.jobs[i])
		return
	}
}
