package core

import (
	"encoding/json"
	"time"

	"douyin/internal/bili"
	"douyin/internal/media"
)

// Wire JSON types shared with tv/android (Models.kt), verified by
// internal/core/contract_test.go and ContractJsonTest.kt.

// Mode is a platform ID in the TV contract.
type Mode string

const (
	ModeTVBox    Mode = "tvbox"
	ModeBili     Mode = "bili"
	ModeHongguo  Mode = "hongguo"
	ModeRenren   Mode = "renren"
	ModeYouTube  Mode = "youtube"
	ModeDouyin   Mode = "douyin"
	ModeTikTok   Mode = "tiktok"
	ModeLive     Mode = "live"
	ModeFanqie   Mode = "fanqie"
	ModeXimalaya Mode = "ximalaya"
	ModeDongpian Mode = "dongpian"
)

// builtinModes are the compiled-in Go modes before dynamic plugins.
var builtinModes = []Mode{ModeTVBox, ModeBili, ModeHongguo, ModeRenren, ModeDouyin, ModeLive, ModeFanqie, ModeXimalaya}

// AllModes is the default mode order (built-ins plus built-in dongpian plugin).
var AllModes = []Mode{ModeTVBox, ModeBili, ModeHongguo, ModeRenren, ModeDouyin, ModeLive, ModeFanqie, ModeXimalaya}

// modes is the default mode list; each Core instance maintains its own dynamic list.
var modes = AllModes

func parseModeIn(s string, list []Mode) (Mode, bool) {
	for _, m := range list {
		if string(m) == s {
			return m, true
		}
	}
	return "", false
}

func parseMode(s string) (Mode, bool) {
	return parseModeIn(s, AllModes)
}

type ModeInfo struct {
	ID           Mode     `json:"id"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Group        string   `json:"group,omitempty"`
	AccentColor  string   `json:"accentColor"`
	IsVertical   bool     `json:"isVertical"`
	Ready        bool     `json:"ready"`
	SignedIn     bool     `json:"signedIn"`
	NeedsLogin   bool     `json:"needsLogin"`
	Capabilities []string `json:"capabilities,omitempty"`
	IconURL      string   `json:"iconUrl,omitempty"`
	IsPlugin     bool     `json:"isPlugin,omitempty"`
}

// Aspect is a card's shape.
const (
	Aspect16x9 = "16:9"
	Aspect2x3  = "2:3"
	Aspect3x4  = "3:4"
	Aspect9x16 = "9:16"
)

type MediaCard struct {
	Source        Mode           `json:"source"`
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Subtitle      string         `json:"subtitle"`
	Author        string         `json:"author"`
	AuthorID      string         `json:"authorId"`
	Cover         string         `json:"cover"`
	CoverFormat   string         `json:"coverFormat"`
	Aspect        string         `json:"aspect"`
	Badge         string         `json:"badge"`
	Score         string         `json:"score"`
	DurationSec   int            `json:"durationSec"`
	ProgressSec   int            `json:"progressSec"`
	Episode       int            `json:"episode"`
	TotalEpisodes int            `json:"totalEpisodes"`
	Ref           int64          `json:"ref"`
	IsLive        bool           `json:"isLive"`
	IsVertical    bool           `json:"isVertical"`
	WatchedAt     *time.Time     `json:"watchedAt"`
	Extra         map[string]any `json:"extra"`
}

type ChannelTab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"` // shelves grid short_feed live mine sources disk
}

type FilterOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type FilterGroup struct {
	Key     string         `json:"key"`
	Label   string         `json:"label"`
	Options []FilterOption `json:"options"`
}

type Shelf struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Aspect  string      `json:"aspect"`
	Items   []MediaCard `json:"items"`
	HasMore bool        `json:"hasMore"`
	Cursor  string      `json:"cursor"`
}

type FeedPage struct {
	Hero       *MediaCard    `json:"hero"`
	Shelves    []Shelf       `json:"shelves"`
	Items      []MediaCard   `json:"items"`
	Filters    []FilterGroup `json:"filters"`
	NextCursor string        `json:"nextCursor"`
	HasMore    bool          `json:"hasMore"`
}

type Episode struct {
	Index       int            `json:"index"`
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Ref         int64          `json:"ref"`
	DurationSec int            `json:"durationSec"`
	URL         string         `json:"url"`
	Extra       map[string]any `json:"extra"`
}

type Route struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Episodes []Episode `json:"episodes"`
}

type Season struct {
	SeriesID string `json:"seriesId"`
	Label    string `json:"label"`
	Title    string `json:"title,omitempty"`
	Upcoming bool   `json:"upcoming,omitempty"`
	Status   string `json:"status,omitempty"`
	Current  bool   `json:"current,omitempty"`
}

type Detail struct {
	PostBody           *bili.PostBody `json:"postBody,omitempty"`
	Card               MediaCard      `json:"card"`
	Description        string         `json:"description"`
	Tags               []string       `json:"tags"`
	Year               string         `json:"year"`
	Area               string         `json:"area"`
	Actors             []string       `json:"actors"`
	Routes             []Route        `json:"routes"`
	ResumeRouteID      string         `json:"resumeRouteId"`
	ResumeEpisodeIndex int            `json:"resumeEpisodeIndex"`
	ResumePositionSec  int            `json:"resumePositionSec"`
	Related            []MediaCard    `json:"related"`
	SeasonLabel        string         `json:"seasonLabel,omitempty"`
	Seasons            []Season       `json:"seasons,omitempty"`
	CanCollect         bool           `json:"canCollect"`
	Collected          bool           `json:"collected"`
	CanFollow          bool           `json:"canFollow"`
	Followed           bool           `json:"followed"`
}

type Comment struct {
	ID         string         `json:"id"`
	Author     string         `json:"author"`
	Avatar     string         `json:"avatar"`
	Text       string         `json:"text"`
	TimeText   string         `json:"timeText"`
	LikeCount  int64          `json:"likeCount"`
	ReplyCount int64          `json:"replyCount"`
	Images     []string       `json:"images,omitempty"`
	Replies    []CommentReply `json:"replies,omitempty"`
}

type CommentReply struct {
	Author string   `json:"author"`
	Text   string   `json:"text"`
	Images []string `json:"images,omitempty"`
}

type CommentPage struct {
	Items      []Comment `json:"items"`
	NextCursor string    `json:"nextCursor"`
	HasMore    bool      `json:"hasMore"`
	// CanPost is whether POST /modes/{mode}/comments takes a comment here.
	CanPost bool `json:"canPost,omitempty"`
}

// CommentPostRequest is POST /api/v1/modes/{mode}/comments: a comment on
// video ID, or with ReplyID a reply in that thread (ReplyToReplyID the
// reply it answers).
type CommentPostRequest struct {
	ID             string `json:"id"`
	Text           string `json:"text"`
	ReplyID        string `json:"replyId,omitempty"`
	ReplyToReplyID string `json:"replyToReplyId,omitempty"`
}

type PlayRequest struct {
	Source       Mode           `json:"source"`
	ID           string         `json:"id"`
	RouteID      string         `json:"routeId"`
	EpisodeIndex int            `json:"episodeIndex"`
	EpisodeID    string         `json:"episodeId"`
	Quality      string         `json:"quality"`
	AudioQuality string         `json:"audioQuality,omitempty"`
	Extra        map[string]any `json:"extra"`
	// KeepLive keeps the older live sessions playing beside this live one
	// (a live grid) instead of releasing them.
	KeepLive bool `json:"keepLive,omitempty"`
}

type Quality struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Active bool   `json:"active"`
}

type RouteRef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type Subtitle struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Lang      string `json:"lang"`
	URL       string `json:"url"`
	Format    string `json:"format"` // vtt srt
	Bilingual bool   `json:"bilingual"`
}

type DanmakuInfo struct {
	Supported  bool   `json:"supported"`
	Mode       string `json:"mode"` // vod live
	Endpoint   string `json:"endpoint"`
	WSEndpoint string `json:"wsEndpoint"`
}

type PlayActions struct {
	CanLike      bool  `json:"canLike"`
	Liked        bool  `json:"liked"`
	CanCollect   bool  `json:"canCollect"`
	Collected    bool  `json:"collected"`
	CanFollow    bool  `json:"canFollow"`
	Followed     bool  `json:"followed"`
	LikeCount    int64 `json:"likeCount"`
	CommentCount int64 `json:"commentCount"`
}

type Chapter struct {
	Title    string `json:"title"`
	StartSec int    `json:"startSec"`
	EndSec   int    `json:"endSec"`
	Cover    string `json:"cover,omitempty"`
}

type PlaySession struct {
	SessionID           string            `json:"sessionId"`
	Source              Mode              `json:"source"`
	ID                  string            `json:"id"`
	Title               string            `json:"title"`
	Subtitle            string            `json:"subtitle"`
	Author              string            `json:"author"`
	AuthorID            string            `json:"authorId,omitempty"`
	AuthorAvatar        string            `json:"authorAvatar,omitempty"`
	Cover               string            `json:"cover"`
	IsLive              bool              `json:"isLive"`
	IsVertical          bool              `json:"isVertical"`
	AspectRatio         float64           `json:"aspectRatio"`
	StreamURL           string            `json:"streamUrl"`
	StreamType          string            `json:"streamType"` // hls dash progressive
	VideoCodec          string            `json:"videoCodec,omitempty"`
	Headers             map[string]string `json:"headers"`
	AudioURL            string            `json:"audioUrl"`
	VolumeGain          float64           `json:"volumeGain,omitempty"`
	DurationSec         int               `json:"durationSec"`
	ResumePositionSec   int               `json:"resumePositionSec"`
	SkipIntroSec        int               `json:"skipIntroSec"`
	SkipOutroSec        int               `json:"skipOutroSec"`
	Qualities           []Quality         `json:"qualities"`
	AudioQualities      []Quality         `json:"audioQualities,omitempty"`
	Routes              []RouteRef        `json:"routes"`
	Episodes            []Episode         `json:"episodes"`
	CurrentEpisodeIndex int               `json:"currentEpisodeIndex"`
	Chapters            []Chapter         `json:"chapters,omitempty"`
	Subtitles           []Subtitle        `json:"subtitles"`
	Danmaku             DanmakuInfo       `json:"danmaku"`
	Actions             PlayActions       `json:"actions"`
	NextCard            *MediaCard        `json:"nextCard"`
}

// Send the stream gain even when normalization is off so the client can toggle it mid-playback.
func (s *PlaySession) setVolumeGain(meta media.LoudnessMeta) {
	if !s.IsLive && meta.Valid {
		s.VolumeGain = media.MetadataGainLinear(meta, media.LoudnessTargetLUFS, media.LoudnessPCMMaxBoostDB, media.LoudnessPCMMaxCutDB)
	}
}

// ProgressReport is POST /api/v1/play/progress.
type ProgressReport struct {
	SessionID    string    `json:"sessionId"`
	Source       Mode      `json:"source"`
	ID           string    `json:"id"`
	EpisodeIndex int       `json:"episodeIndex"`
	Ref          int64     `json:"ref"`
	PositionSec  int       `json:"positionSec"`
	DurationSec  int       `json:"durationSec"`
	Finished     bool      `json:"finished"`
	Flush        bool      `json:"flush,omitempty"`
	Card         MediaCard `json:"card"`
}

// Interaction is POST /api/v1/play/interact.
type Interaction struct {
	Source   Mode   `json:"source"`
	ID       string `json:"id"`
	AuthorID string `json:"authorId"`
	Action   string `json:"action"` // like collect follow coin triple dislike
	On       bool   `json:"on"`
}

type DanmakuItem struct {
	TimeSec float64 `json:"timeSec"`
	Text    string  `json:"text"`
	Color   string  `json:"color"`
	Mode    int     `json:"mode"` // 1 scroll, 4 bottom, 5 top
	Size    int     `json:"size"`
}

type SearchSection struct {
	Source    Mode        `json:"source"`
	Kind      string      `json:"kind,omitempty"`
	Label     string      `json:"label"`
	Items     []MediaCard `json:"items"`
	Error     string      `json:"error"`
	ErrorCode string      `json:"errorCode,omitempty"`
	// NextCursor pages a single-mode search; "" when there is no more.
	NextCursor   string   `json:"nextCursor,omitempty"`
	LocalType3   []string `json:"localType3,omitempty"`
	SkippedType3 []string `json:"skippedType3,omitempty"`
}

type QRStart struct {
	SessionID       string `json:"sessionId"`
	QRURL           string `json:"qrUrl"`
	UserCode        string `json:"userCode"`
	VerificationURL string `json:"verificationUrl"`
	ExpiresInSec    int    `json:"expiresInSec"`
	PollIntervalSec int    `json:"pollIntervalSec,omitempty"`
	Hint            string `json:"hint"`
}

// QR poll statuses.
const (
	QRWaiting   = "waiting"
	QRScanned   = "scanned"
	QRConfirmed = "confirmed"
	QRExpired   = "expired"
	QRFailed    = "failed"
)

type QRPoll struct {
	QRURL    string `json:"qrUrl,omitempty"`
	SlowDown bool   `json:"slowDown,omitempty"`
	Status   string `json:"status"`
	Account  string `json:"account"`
	Message  string `json:"message"`
}

type AuthState struct {
	SignedIn bool   `json:"signedIn"`
	Account  string `json:"account"`
	CanQR    bool   `json:"canQr"`
	// CanImport is whether POST /auth/{mode}/import takes cookies.
	CanImport bool `json:"canImport"`
}

// DownloadRequest is POST /api/v1/downloads: what to play, as a PlayRequest
// names it, and the card to show while it saves.
type DownloadRequest struct {
	Source       Mode   `json:"source"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	Subtitle     string `json:"subtitle"`
	Author       string `json:"author"`
	Cover        string `json:"cover"`
	Aspect       string `json:"aspect"`
	RouteID      string `json:"routeId"`
	EpisodeIndex int    `json:"episodeIndex"`
	EpisodeID    string `json:"episodeId"`
	Quality      string `json:"quality"`
	AudioQuality string `json:"audioQuality"`
}

// Download statuses.
const (
	DownloadQueued      = "queued"
	DownloadDownloading = "downloading"
	DownloadCompleted   = "completed"
	DownloadFailed      = "failed"
	DownloadCanceled    = "canceled"
)

// DownloadItem is one offline download. FileURL plays it: a single file, or
// with StreamType "hls" a local playlist.
type DownloadItem struct {
	JobID        string  `json:"jobId"`
	Source       Mode    `json:"source"`
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	Subtitle     string  `json:"subtitle"`
	Author       string  `json:"author"`
	Cover        string  `json:"cover"`
	Aspect       string  `json:"aspect"`
	EpisodeIndex int     `json:"episodeIndex"`
	EpisodeID    string  `json:"episodeId"`
	Quality      string  `json:"quality"`
	MediaType    string  `json:"mediaType"`  // video audio
	StreamType   string  `json:"streamType"` // progressive hls
	Status       string  `json:"status"`
	Progress     float64 `json:"progress"`
	BytesDone    int64   `json:"bytesDone"`
	BytesTotal   int64   `json:"bytesTotal"`
	FilePath     string  `json:"filePath"`
	FileURL      string  `json:"fileUrl"`
	Error        string  `json:"error"`
	CreatedAt    string  `json:"createdAt"`
	UpdatedAt    string  `json:"updatedAt"`
}

type DownloadList struct {
	Items []DownloadItem `json:"items"`
}

// Event is one frame of WS /api/v1/events.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// bridgeRequest and bridgeReply are WS /api/v1/native/bridge frames.
type bridgeRequest struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params"`
}

type bridgeReply struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}
