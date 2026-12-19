package ui

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Hatari130/DinoMusic/internal/storage"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)


const (
	logicalWidth  = 340
	logicalHeight = 420

	wmDestroy      = 0x0002
	wmSize         = 0x0005
	wmActivate     = 0x0006
	wmEraseBkgnd   = 0x0014
	wmClose        = 0x0010
	wmKeyDown      = 0x0100
	wmCommand      = 0x0111
	wmHotKey       = 0x0312
	wmLButtonDown  = 0x0201
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmTrayCallback = 0x8000 + 101

	waInactive = 0
	vkEscape   = 0x1B
	vkS        = 0x53

	modAlt      = 0x0001
	modNoRepeat = 0x4000
	hotKeyID    = 0xB171

	wsPopup        = 0x80000000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080

	swHide = 0
	swShow = 5

	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	hwndTopmost   = ^uintptr(0) // -1

	spiGetWorkArea = 0x0030

	dwmwaWindowCornerPreference = 33
	dwmwaBorderColor            = 34
	dwmwcpDoNotRound            = 1
	dwmwaColorNone              = 0xFFFFFFFE

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	imageIcon       = 1
	lrLoadFromFile  = 0x00000010
	lrDefaultSize   = 0x00000040
	mfString        = 0x00000000
	mfSeparator     = 0x00000800
	tpmRightButton  = 0x0002
	tpmBottomAlign  = 0x0020
	tpmRightAlign   = 0x0008
	tpmReturnCmd    = 0x0100

	menuPlayPause = 1001
	menuPrev      = 1002
	menuNext      = 1003
	menuSearch    = 1004
	menuAutoStart = 1005
	menuExit      = 1006
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	uxtheme  = windows.NewLazySystemDLL("uxtheme.dll")

	procRegisterClassExW          = user32.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32.NewProc("CreateWindowExW")
	procDefWindowProcW            = user32.NewProc("DefWindowProcW")
	procDestroyWindow             = user32.NewProc("DestroyWindow")
	procPostQuitMessage           = user32.NewProc("PostQuitMessage")
	procGetMessageW               = user32.NewProc("GetMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procShowWindow                = user32.NewProc("ShowWindow")
	procSetWindowPos              = user32.NewProc("SetWindowPos")
	procSetForegroundWindow       = user32.NewProc("SetForegroundWindow")
	procIsWindowVisible           = user32.NewProc("IsWindowVisible")
	procSystemParametersInfoW     = user32.NewProc("SystemParametersInfoW")
	procGetDpiForWindow           = user32.NewProc("GetDpiForWindow")
	procSetProcessDpiAwarenessCtx = user32.NewProc("SetProcessDpiAwarenessContext")
	procRegisterHotKey            = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey          = user32.NewProc("UnregisterHotKey")
	procLoadImageW                = user32.NewProc("LoadImageW")
	procDestroyIcon               = user32.NewProc("DestroyIcon")
	procCreatePopupMenu           = user32.NewProc("CreatePopupMenu")
	procAppendMenuW               = user32.NewProc("AppendMenuW")
	procTrackPopupMenuEx          = user32.NewProc("TrackPopupMenuEx")
	procDestroyMenu               = user32.NewProc("DestroyMenu")
	procGetCursorPos              = user32.NewProc("GetCursorPos")
	procPostMessageW              = user32.NewProc("PostMessageW")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	procDwmSetWindowAttribute    = dwmapi.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrameIntoClient = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type rect struct {
	Left, Top, Right, Bottom int32
}

type point struct {
	X, Y int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type dwmMargins struct {
	Left, Right, Top, Bottom int32
}

type notifyIconData struct {
	Size             uint32
	Hwnd             uintptr
	ID               uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	TimeoutOrVersion uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GuidItem         [16]byte
	BalloonIcon      uintptr
}

type TrayApp struct {
	baseURL             string
	appDataDir          string
	hwnd                uintptr
	chromium            *edge.Chromium
	webViewReady        bool
	webViewInitializing bool
	pendingFocusSearch  bool
	isPinned            bool
	tvZoomed            bool
	isPlaying           bool
	lastDeactivateHide  time.Time
	idleIcon            uintptr
	playingIcon         uintptr
}

var activeApp *TrayApp

func Run(baseURL, appDataDir string, dinoIdleICO, dinoPlayingICO []byte) {
	runtime.LockOSThread()

	// 启用 Per-Monitor V2 DPI 感知
	_, _, _ = procSetProcessDpiAwarenessCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	// 安全启用 Win11 原生系统暗色菜单主题（AllowDark = 1）
	enableDarkModeMenus()

	// WebView2 启动参数：限制 10MB 缓存并禁止后台组件更新
	_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--disk-cache-size=10485760 --media-cache-size=10485760 --disable-component-update")

	app := &TrayApp{baseURL: baseURL, appDataDir: appDataDir}
	activeApp = app

	app.idleIcon = loadIconFromBytes(dinoIdleICO)
	app.playingIcon = loadIconFromBytes(dinoPlayingICO)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("DinoMusicWindowClass")
	title, _ := syscall.UTF16PtrFromString("DinoMusic")

	blackBrush, _, _ := procCreateSolidBrush.Call(0)
	wc := wndClassEx{
		Size:       uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:    syscall.NewCallback(wndProc),
		Instance:   hInst,
		Icon:       app.idleIcon,
		IconSm:     app.idleIcon,
		Background: blackBrush,
		ClassName:  className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, logicalWidth, logicalHeight,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	app.hwnd = hwnd

	enableTransparentFrameless(hwnd)
	app.positionToBottomRight()
	_, _, _ = procRegisterHotKey.Call(hwnd, hotKeyID, modAlt|modNoRepeat, vkS)
	app.addTrayIcon()

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	app.cleanup()
}

func (a *TrayApp) cleanup() {
	_, _, _ = procUnregisterHotKey.Call(a.hwnd, hotKeyID)
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = a.hwnd
	nid.ID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	if a.idleIcon != 0 {
		_, _, _ = procDestroyIcon.Call(a.idleIcon)
	}
	if a.playingIcon != 0 {
		_, _, _ = procDestroyIcon.Call(a.playingIcon)
	}
}

func (a *TrayApp) ensureWebView() {
	if a.webViewReady || a.webViewInitializing {
		return
	}
	a.webViewInitializing = true
	defer func() {
		a.webViewInitializing = false
	}()

	ch := edge.NewChromium()
	ch.DataPath = filepath.Join(a.appDataDir, "WebView2")
	ch.MessageCallback = a.handleWebMessage
	ch.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2NavigationCompletedEventArgs) {
		if a.pendingFocusSearch {
			a.pendingFocusSearch = false
			a.sendHostCommand("focusSearch")
		}
	}
	if !ch.Embed(a.hwnd) {
		return
	}
	if ctrl := ch.GetController(); ctrl != nil {
		if ctrl2 := ctrl.GetICoreWebView2Controller2(); ctrl2 != nil {
			_ = ctrl2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0})
		}
	}
	if settings, err := ch.GetSettings(); err == nil && settings != nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutIsStatusBarEnabled(false)
		_ = settings.PutIsZoomControlEnabled(false)
	}
	ch.Resize()
	ch.Navigate(a.baseURL + "/")
	a.chromium = ch
	a.webViewReady = true
}

func (a *TrayApp) sendHostCommand(cmd string) {
	if !a.webViewReady || a.chromium == nil {
		return
	}
	b, _ := json.Marshal(map[string]string{"type": cmd})
	a.chromium.Eval("window.__biliHostCmd && window.__biliHostCmd(" + string(b) + ");")
}

func (a *TrayApp) handleWebMessage(raw string) {
	var msg struct {
		Type      string `json:"type"`
		Pinned    bool   `json:"pinned"`
		Zoomed    bool   `json:"zoomed"`
		IsPlaying bool   `json:"isPlaying"`
		Title     string `json:"title"`
		Author    string `json:"author"`
	}
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		return
	}
	switch msg.Type {
	case "hide":
		a.hidePopover()
	case "tvZoom":
		if a.tvZoomed != msg.Zoomed {
			a.tvZoomed = msg.Zoomed
			a.positionToBottomRight()
		}
	case "pinChanged":
		a.isPinned = msg.Pinned
	case "playbackState":
		a.isPlaying = msg.IsPlaying
		a.updateTrayIcon(msg.IsPlaying, msg.Title, msg.Author)
	}
}

func (a *TrayApp) positionToBottomRight() {
	var wa rect
	_, _, _ = procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
	dpi, _, _ := procGetDpiForWindow.Call(a.hwnd)
	if dpi == 0 {
		dpi = 96
	}
	scale := float64(dpi) / 96.0
	w := int32(float64(logicalWidth) * scale)
	h := int32(float64(logicalHeight) * scale)
	margin := int32(10.0 * scale)
	if a.tvZoomed {
		// 大画面保留搜索栏、进度条与播放控制。在小屏幕上以工作区为上限。
		w = max(w, min(int32(696*scale), wa.Right-wa.Left-2*margin))
		h = max(h, min(int32(632*scale), wa.Bottom-wa.Top-2*margin))
	}
	x := wa.Right - w - margin
	y := wa.Bottom - h - margin
	_, _, _ = procSetWindowPos.Call(a.hwnd, hwndTopmost, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoActivate)
	if a.chromium != nil {
		a.chromium.Resize()
	}
}

func (a *TrayApp) isVisible() bool {
	ret, _, _ := procIsWindowVisible.Call(a.hwnd)
	return ret != 0
}

func (a *TrayApp) showPopover() {
	log.Println("showPopover enter")
	a.positionToBottomRight()
	_, _, _ = procShowWindow.Call(a.hwnd, swShow)
	_, _, _ = procSetForegroundWindow.Call(a.hwnd)
	a.ensureWebView()
	if a.chromium != nil {
		_ = a.chromium.Show()
		a.chromium.Resize()
	}
	log.Println("showPopover done")
}

func (a *TrayApp) hidePopover() {
	if a.isVisible() {
		log.Println("hidePopover hiding window")
		_, _, _ = procShowWindow.Call(a.hwnd, swHide)
		// 同步 WebView2 的可见性，收起时释放视频，保留后台音频。
		if a.chromium != nil {
			_ = a.chromium.Hide()
		}
	}
}

func (a *TrayApp) toggleFromTray() {
	log.Printf("toggleFromTray visible=%v pinned=%v sinceDeact=%v", a.isVisible(), a.isPinned, time.Since(a.lastDeactivateHide))
	// 350ms 防闪烁
	if time.Since(a.lastDeactivateHide) < 350*time.Millisecond {
		return
	}
	if a.isVisible() {
		a.hidePopover()
	} else {
		a.showPopover()
	}
}

func (a *TrayApp) showAndFocusSearch() {
	a.showPopover()
	if a.webViewReady {
		a.sendHostCommand("focusSearch")
	} else {
		a.pendingFocusSearch = true
	}
}

func (a *TrayApp) addTrayIcon() {
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = a.hwnd
	nid.ID = 1
	nid.Flags = nifMessage | nifIcon | nifTip
	nid.CallbackMessage = wmTrayCallback
	nid.Icon = a.idleIcon
	copyUTF16(nid.Tip[:], "DinoMusic - 空闲")
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (a *TrayApp) updateTrayIcon(isPlaying bool, title, author string) {
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = a.hwnd
	nid.ID = 1
	nid.Flags = nifIcon | nifTip
	if isPlaying {
		nid.Icon = a.playingIcon
	} else {
		nid.Icon = a.idleIcon
	}

	tip := "DinoMusic - 空闲"
	if strings.TrimSpace(title) != "" {
		prefix := "❚❚ "
		if isPlaying {
			prefix = "▶ "
		}
		if strings.TrimSpace(author) != "" {
			tip = prefix + title + " - " + author
		} else {
			tip = prefix + title
		}
	}
	runes := []rune(tip)
	if len(runes) > 60 {
		tip = string(runes[:57]) + "..."
	}
	copyUTF16(nid.Tip[:], tip)
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (a *TrayApp) showContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	playLabel := "▶  播放"
	if a.isPlaying {
		playLabel = "❚❚  暂停"
	}
	autoLabel := "○  开机自启"
	if storage.IsAutoStartEnabled() {
		autoLabel = "✓  开机自启（已开启）"
	}

	appendMenuItem(hMenu, mfString, menuPlayPause, playLabel)
	appendMenuItem(hMenu, mfString, menuPrev, "⏮  上一首")
	appendMenuItem(hMenu, mfString, menuNext, "⏭  下一首")
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, menuSearch, "⌕  打开并搜索\tAlt+S")
	appendMenuItem(hMenu, mfString, menuAutoStart, autoLabel)
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, menuExit, "✕  退出")

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(a.hwnd)

	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmRightButton|tpmBottomAlign|tpmRightAlign|tpmReturnCmd,
		uintptr(pt.X), uintptr(pt.Y),
		a.hwnd, 0,
	)
	_, _, _ = procPostMessageW.Call(a.hwnd, 0, 0, 0)

	switch cmd {
	case menuPlayPause:
		a.sendHostCommand("togglePlay")
	case menuPrev:
		a.sendHostCommand("prev")
	case menuNext:
		a.sendHostCommand("next")
	case menuSearch:
		a.showAndFocusSearch()
	case menuAutoStart:
		_ = storage.SetAutoStartEnabled(!storage.IsAutoStartEnabled())
	case menuExit:
		_, _, _ = procDestroyWindow.Call(a.hwnd)
	}
}

func appendMenuItem(hMenu uintptr, flags uint32, id uintptr, text string) {
	if text == "" {
		_, _, _ = procAppendMenuW.Call(hMenu, uintptr(flags), id, 0)
		return
	}
	p, _ := syscall.UTF16PtrFromString(text)
	_, _, _ = procAppendMenuW.Call(hMenu, uintptr(flags), id, uintptr(unsafe.Pointer(p)))
}

func logCrash(r any) {
	p := filepath.Join(storage.AppDataDir(), "crash.log")
	content := fmt.Sprintf("[%s] PANIC: %v\n%s\n\n", time.Now().Format(time.RFC3339), r, string(debug.Stack()))
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, _ = f.WriteString(content)
		_ = f.Close()
	}
}

func wndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	defer func() {
		if r := recover(); r != nil {
			logCrash(r)
		}
	}()
	a := activeApp
	switch message {
	case wmEraseBkgnd:
		return 1
	case wmSize:
		if a != nil && a.chromium != nil {
			a.chromium.Resize()
		}
		return 0
	case wmActivate:
		if a != nil && (wParam&0xFFFF) == waInactive && !a.isPinned && a.isVisible() {
			a.lastDeactivateHide = time.Now()
			a.hidePopover()
		}
		return 0
	case wmHotKey:
		if a != nil && wParam == hotKeyID {
			a.showAndFocusSearch()
		}
		return 0
	case wmKeyDown:
		if a != nil && wParam == vkEscape {
			a.hidePopover()
			return 0
		}
	case wmTrayCallback:
		if a != nil {
			switch lParam {
			case wmLButtonDown:
				a.toggleFromTray()
			case wmRButtonUp:
				a.showContextMenu()
			}
		}
		return 0
	case wmClose:
		if a != nil {
			a.hidePopover()
		}
		return 0
	case wmDestroy:
		log.Println("WM_DESTROY received, posting quit message.")
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}

func enableDarkModeMenus() {
	if err := uxtheme.Load(); err != nil {
		return
	}
	h := windows.Handle(uxtheme.Handle())
	if addr, err := windows.GetProcAddressByOrdinal(h, 135); err == nil && addr != 0 {
		_, _, _ = syscall.SyscallN(addr, 1) // AllowDark
	}
	if addr, err := windows.GetProcAddressByOrdinal(h, 136); err == nil && addr != 0 {
		_, _, _ = syscall.SyscallN(addr) // FlushMenuThemes
	}
}

func enableTransparentFrameless(hwnd uintptr) {
	corner := int32(dwmwcpDoNotRound)
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))
	border := uint32(dwmwaColorNone)
	_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), unsafe.Sizeof(border))
	margins := dwmMargins{Left: -1, Right: -1, Top: -1, Bottom: -1}
	_, _, _ = procDwmExtendFrameIntoClient.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
}

func loadIconFromBytes(data []byte) uintptr {
	tmp, err := os.CreateTemp("", "dinomusic_ico_*.ico")
	if err != nil {
		return 0
	}
	path := tmp.Name()
	_, _ = tmp.Write(data)
	_ = tmp.Close()
	defer os.Remove(path)

	p, _ := syscall.UTF16PtrFromString(path)
	h, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, 0, 0, lrLoadFromFile|lrDefaultSize)
	return h
}

func copyUTF16(dst []uint16, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	n := len(u)
	if n > len(dst) {
		n = len(dst)
		u[n-1] = 0
	}
	copy(dst, u[:n])
}
