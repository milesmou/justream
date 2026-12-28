package app

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// hongguo_logo.png is the MyHongguo rounded-square badge at 128 pixels.
//
//go:embed hongguo_logo.png
var hongguoLogoPNG []byte

// hongguoLogo is the MyHongguo mode icon, shown in the top-left brand switcher
// and MyHongguo views.
var hongguoLogo = mustDecodeBitmap(hongguoLogoPNG)

// bili_logo.png is the MyBili rounded-square badge at 128 pixels, drawn from
// resources/bilibili-icon.svg.
//
//go:embed bili_logo.png
var biliLogoPNG []byte

// biliLogo is the MyBili mode icon, shown in the top-left brand switcher and
// brand menu.
var biliLogo = mustDecodeBitmap(biliLogoPNG)

// renren_logo.png is the MyRenren rounded-square badge at 128 pixels, drawn
// from resources/renren-icon.svg.
//
//go:embed renren_logo.png
var renrenLogoPNG []byte

// renrenLogo is the MyRenren mode icon, shown in the top-left brand switcher
// and brand menu.
var renrenLogo = mustDecodeBitmap(renrenLogoPNG)

// tvbox_logo.png is the MyTV rounded-square badge at 128 pixels, drawn from
// resources/tvbox-icon.svg.
//
//go:embed tvbox_logo.png
var tvboxLogoPNG []byte

// tvboxLogo is the MyTV mode icon, shown in the top-left brand switcher and
// brand menu.
var tvboxLogo = mustDecodeBitmap(tvboxLogoPNG)

// live_logo.png is the pre-rendered 128x128 rounded-square MyLive badge.
//
//go:embed live_logo.png
var liveLogoPNG []byte

// liveLogo is the MyLive mode icon, shown in the top-left brand switcher,
// edge dock, and brand menu.
var liveLogo = mustDecodeBitmap(liveLogoPNG)

//go:embed plat_huya.png
var platHuyaPNG []byte

//go:embed plat_douyu.png
var platDouyuPNG []byte

//go:embed plat_bili.png
var platBiliPNG []byte

var (
	platHuyaLogo  = mustDecodeBitmap(platHuyaPNG)
	platDouyuLogo = mustDecodeBitmap(platDouyuPNG)
	platBiliLogo  = mustDecodeBitmap(platBiliPNG)
)

func mustDecodeBitmap(data []byte) *ui.Bitmap {
	b, err := ui.DecodeBitmap(data)
	if err != nil {
		panic(err)
	}
	return b
}
