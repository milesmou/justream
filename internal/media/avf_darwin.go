//go:build darwin && !headless

// Package media bridges AVFoundation/CoreMedia/CoreVideo primitives on macOS.
package media

import (
	"runtime"
	"structs"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const NativeAvailable = true

type cmTime struct {
	_         structs.HostLayout
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

type cmTimeRange struct {
	_               structs.HostLayout
	Start, Duration cmTime
}

func (t cmTime) valid() bool { return t.Flags&1 != 0 && t.Timescale != 0 }
func (t cmTime) dur() time.Duration {
	if !t.valid() {
		return 0
	}
	scale := int64(t.Timescale)
	return time.Duration(t.Value/scale)*time.Second + time.Duration(t.Value%scale)*time.Second/time.Duration(scale)
}

var (
	cvPixelBufferLock   func(pb uintptr, flags uint64) int32
	cvPixelBufferUnlock func(pb uintptr, flags uint64) int32
	cvPixelBufferBase   func(pb uintptr) unsafe.Pointer
	cvPixelBufferStride func(pb uintptr) uintptr
	cvPixelBufferWidth  func(pb uintptr) uintptr
	cvPixelBufferHeight func(pb uintptr) uintptr
	cfRelease           func(p uintptr)

	clsString, clsURL, clsNumber, clsDict, clsAsset, clsValue objc.Class
)

func sel(s string) objc.SEL { return objc.RegisterName(s) }

func init() {
	for _, p := range []string{"Foundation", "AVFoundation", "CoreMedia", "CoreVideo"} {
		h, err := purego.Dlopen("/System/Library/Frameworks/"+p+".framework/"+p, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		switch p {
		case "CoreMedia":
			purego.RegisterLibFunc(&cfRelease, h, "CFRelease")
		case "CoreVideo":
			purego.RegisterLibFunc(&cvPixelBufferLock, h, "CVPixelBufferLockBaseAddress")
			purego.RegisterLibFunc(&cvPixelBufferUnlock, h, "CVPixelBufferUnlockBaseAddress")
			purego.RegisterLibFunc(&cvPixelBufferBase, h, "CVPixelBufferGetBaseAddress")
			purego.RegisterLibFunc(&cvPixelBufferStride, h, "CVPixelBufferGetBytesPerRow")
			purego.RegisterLibFunc(&cvPixelBufferWidth, h, "CVPixelBufferGetWidth")
			purego.RegisterLibFunc(&cvPixelBufferHeight, h, "CVPixelBufferGetHeight")
		}
	}
	clsString, clsURL, clsNumber = objc.GetClass("NSString"), objc.GetClass("NSURL"), objc.GetClass("NSNumber")
	clsDict, clsAsset = objc.GetClass("NSMutableDictionary"), objc.GetClass("AVURLAsset")
	clsValue = objc.GetClass("NSValue")
}

func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	return objc.ID(clsString).Send(sel("stringWithUTF8String:"), unsafe.Pointer(&b[0]))
}

func nsInt(n int) objc.ID   { return objc.ID(clsNumber).Send(sel("numberWithLong:"), n) }
func nsBool(b bool) objc.ID { return objc.ID(clsNumber).Send(sel("numberWithBool:"), b) }

func nsDict(kv ...any) objc.ID {
	d := objc.ID(clsDict).Send(sel("dictionary"))
	for i := 0; i < len(kv); i += 2 {
		d.Send(sel("setObject:forKey:"), kv[i+1].(objc.ID), nsString(kv[i].(string)))
	}
	return d
}

// Cocoa autoreleased objects belong to an OS thread, not a Go goroutine.
func autorelease() func() {
	runtime.LockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("alloc")).Send(sel("init"))
	return func() { pool.Send(sel("drain")); runtime.UnlockOSThread() }
}
