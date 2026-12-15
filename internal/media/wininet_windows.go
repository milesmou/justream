package media

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wininet             = windows.NewLazySystemDLL("wininet.dll")
	internetOpen        = wininet.NewProc("InternetOpenW")
	internetSetOption   = wininet.NewProc("InternetSetOptionW")
	internetQueryOption = wininet.NewProc("InternetQueryOptionW")
	internetCloseHandle = wininet.NewProc("InternetCloseHandle")
	localFree           = windows.NewLazySystemDLL("kernel32.dll").NewProc("LocalFree")

	mfProxyState       loopbackProxyState
	mfProxySession     winINetSession // accessed only under mfProxyState's lock
	winINetOverrideSet bool           // accessed only under mfProxyState's lock
)

// SyncLoopbackProxy runs at startup and before each local stream. MF can
// open its own Internet sessions for HLS segments after resolving the
// playlist through our no-proxy locator (#772).
func SyncLoopbackProxy() {
	err := mfProxyState.sync(func() (loopbackProxyConfig, error) {
		s, err := readInternetProxySettings()
		if err != nil {
			return loopbackProxyConfig{}, err
		}
		c := manualLoopbackProxy(s.server, s.override, s.pac, s.detect)
		c.snapshot = fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%t", s.enabled, s.server, s.override, s.pac, s.detect)
		return c, nil
	}, mfProxySession.apply)
	if err != nil {
		log.Printf("media: WinINet loopback proxy: %v", err)
	}
}

const (
	openPreconfig       = 0
	optionPerConnection = 75
	perConnFlags        = 1
	perConnProxyServer  = 2
	perConnProxyBypass  = 3
	perConnAutoURL      = 4
	perConnAutoDetect   = 5
	proxyTypeDirect     = 1
	proxyTypeProxy      = 2
)

// INTERNET_PER_CONN_OPTIONW's union holds a DWORD, LPWSTR or FILETIME.
type internetOption struct {
	key   uint32
	value uint64
}

type internetOptionList struct {
	size          uint32
	connection    *uint16
	count, failed uint32
	options       *internetOption
}

type winINetSession uintptr

func (h *winINetSession) apply(c loopbackProxyConfig) error {
	if c.server == "" {
		if *h == 0 && !winINetOverrideSet {
			return nil
		}
		if err := h.open(); err != nil {
			return err
		}
		if err := restoreWinINetProxy(*h); err != nil {
			return err
		}
		internetCloseHandle.Call(uintptr(*h))
		*h = 0
		winINetOverrideSet = true
		log.Print("media: refreshed WinINet proxy from system settings")
		return nil
	}
	if err := h.open(); err != nil {
		return err
	}
	var pins runtime.Pinner
	defer pins.Unpin()
	options, err := proxyOptions(c, &pins)
	if err != nil {
		return err
	}
	list := internetOptionList{count: uint32(len(options)), options: &options[0]}
	list.size = uint32(unsafe.Sizeof(list))
	if err := h.set(optionPerConnection, unsafe.Pointer(&list), uintptr(list.size)); err != nil {
		return err
	}
	winINetOverrideSet = true
	log.Print("media: applied WinINet loopback bypass for this process")
	return nil
}

func (h *winINetSession) open() error {
	for _, proc := range []*windows.LazyProc{internetOpen, internetSetOption, internetQueryOption, internetCloseHandle, localFree} {
		if err := proc.Find(); err != nil {
			return err
		}
	}
	if *h != 0 {
		return nil
	}
	agent, _ := windows.UTF16PtrFromString("MyDouyin")
	session, _, err := internetOpen.Call(uintptr(unsafe.Pointer(agent)), openPreconfig, 0, 0, 0)
	if session == 0 {
		return fmt.Errorf("InternetOpenW: %w", err)
	}
	*h = winINetSession(session)
	return nil
}

func restoreWinINetProxy(h winINetSession) error {
	options := [5]internetOption{
		{key: perConnFlags},
		{key: perConnProxyServer},
		{key: perConnProxyBypass},
		{key: perConnAutoURL},
		{key: perConnAutoDetect},
	}
	list := internetOptionList{
		size:    uint32(unsafe.Sizeof(internetOptionList{})),
		count:   uint32(len(options)),
		options: &options[0],
	}
	size := list.size
	ok, _, err := internetQueryOption.Call(0, optionPerConnection, uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return fmt.Errorf("InternetQueryOptionW(%d): %w", optionPerConnection, err)
	}
	defer func() {
		for i := 1; i <= 3; i++ {
			if options[i].value != 0 {
				localFree.Call(uintptr(options[i].value))
			}
		}
	}()
	if err := h.set(optionPerConnection, unsafe.Pointer(&list), uintptr(list.size)); err != nil {
		return err
	}
	return nil
}

func proxyOptions(c loopbackProxyConfig, pins *runtime.Pinner) ([3]internetOption, error) {
	opts := [3]internetOption{{perConnFlags, proxyTypeDirect | proxyTypeProxy}, {key: perConnProxyServer}, {key: perConnProxyBypass}}
	for i, s := range []string{c.server, c.bypass} {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			return opts, err
		}
		pins.Pin(p) // The union's integer representation hides the pointer from Go.
		opts[i+1].value = uint64(uintptr(unsafe.Pointer(p)))
	}
	return opts, nil
}

// Option 75 affects the whole process on an InternetOpen handle, but writes
// system settings on NULL. Never fall back to NULL, even on open failure.
// https://learn.microsoft.com/windows/win32/wininet/option-flags
func (h winINetSession) set(option uintptr, data unsafe.Pointer, size uintptr) error {
	if h == 0 {
		return errors.New("refusing to set global WinINet options")
	}
	if ok, _, err := internetSetOption.Call(uintptr(h), option, uintptr(data), size); ok == 0 {
		return fmt.Errorf("InternetSetOptionW(%d): %w", option, err)
	}
	return nil
}
