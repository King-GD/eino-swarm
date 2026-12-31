package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/desktop"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const (
	restartText     = 100
	restartMinimize = 101
	restartForce    = 102
)

type restartDialog struct {
	*restartWait
	zh   bool
	last string
}

func restartChinese(locale string) bool {
	switch config.NormalizeLocale(locale) {
	case config.LocaleZh:
		return true
	case config.LocaleEn:
		return false
	}
	langs, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return len(langs) > 0 && strings.HasPrefix(strings.ToLower(langs[0]), "zh")
}

func (d *restartDialog) status(elapsed time.Duration) string {
	if elapsed < restartBudget {
		seconds := int((restartBudget - elapsed + time.Second - 1) / time.Second)
		if d.zh {
			return fmt.Sprintf("正在等待旧版退出，随后会自动启动新版。\n如果仍未完成，%d 秒后可以选择强制停止。", seconds)
		}
		return fmt.Sprintf("The new version will open when the previous one exits.\nYou can choose to force stop it in %d s.", seconds)
	}
	switch restartPhase(d.phase.Load()) {
	case stoppingOld:
		if d.zh {
			return "正在停止旧进程，随后会自动启动新版。"
		}
		return "Stopping the previous process. The new version will open automatically."
	case needPermission:
		if d.zh {
			return "点击下方按钮后，Windows 会请求管理员授权。授权仅用于停止旧进程，新版仍以普通权限启动。"
		}
		return "Windows will ask for permission to stop only the previous process. The new version will open with normal permissions."
	case consentCancelled:
		if d.zh {
			return "已取消授权。可以继续等待旧版退出，或再次点击按钮授权。"
		}
		return "Permission was cancelled. Keep waiting for the previous version to exit or click again to retry."
	case consentUnavailable:
		if d.zh {
			return "暂时无法安全停止旧进程。可以重试，或请管理员协助关闭旧版。旧版退出后会自动继续。"
		}
		return "The previous process could not be stopped safely. Retry or ask an administrator to close it. The update will continue automatically."
	case needCheckpoint:
		if d.zh {
			return "正在等待旧版确认任务已保存。点击按钮会重新确认，保存成功后才会停止旧进程。"
		}
		return "Waiting for the previous version to save your tasks. The button retries saving before stopping the process."
	default:
		if d.zh {
			return "旧版还没有退出。可以继续等待，或强制停止旧进程并启动新版。正在进行的操作可能中断。"
		}
		return "The previous version is still running. Keep waiting or force stop it to open the new version. This may interrupt work in progress."
	}
}

// Standard Win32 dialog units scale with the system font and DPI. Build
// DLGTEMPLATE in memory so both Windows architectures use the same controls
// before WebView2 starts. Only minimize can be the default action.
func (d *restartDialog) template() []uint16 {
	title, mini, force := desktop.DisplayName+" update", "Minimize", "Force stop and start new version"
	if d.zh {
		title, mini, force = desktop.DisplayName+" 正在更新", "最小化", "强制停止旧进程并启动新版"
	}
	const dialog = w32.WS_POPUP | w32.WS_VISIBLE | w32.WS_CAPTION | w32.WS_SYSMENU | w32.WS_MINIMIZEBOX | 0x800 | 0x40 // DS_CENTER | DS_SETFONT
	buf := []uint16{dialog & 0xffff, dialog >> 16, 0, 0, 3, 0, 0, 284, 94, 0, 0}
	add := func(s string) { buf = append(buf, utf16.Encode([]rune(s))...); buf = append(buf, 0) }
	add(title)
	buf = append(buf, 10)
	add("Segoe UI")
	item := func(id, class, x, y, width, height uint16, style uint32, label string) {
		if len(buf)%2 != 0 {
			buf = append(buf, 0)
		}
		style |= w32.WS_CHILD
		buf = append(buf, uint16(style), uint16(style>>16), 0, 0, x, y, width, height, id, 0xffff, class)
		add(label)
		buf = append(buf, 0)
	}
	item(restartText, 0x82, 12, 12, 260, 44, w32.WS_VISIBLE, d.status(time.Since(d.start)))
	item(restartMinimize, 0x80, 12, 61, 72, 21, w32.WS_VISIBLE|w32.WS_TABSTOP|1, mini)
	item(restartForce, 0x80, 90, 61, 182, 21, w32.WS_TABSTOP, force)
	return buf
}

var (
	dialogBox         = windows.NewLazySystemDLL("user32.dll").NewProc("DialogBoxIndirectParamW")
	restartCallback   = windows.NewCallback(restartDialogProc)
	restartDialogs    sync.Map
	nextRestartDialog atomic.Uintptr
)

func showRestartDialog(w *restartWait, locale string) {
	if testing.Testing() && os.Getenv("ZWAI_TEST_WINDOWS_RESTART_DIALOG") != "1" {
		return
	}
	d := &restartDialog{restartWait: w, zh: restartChinese(locale)}
	id := nextRestartDialog.Add(1)
	restartDialogs.Store(id, d)
	defer restartDialogs.Delete(id)
	buf := d.template()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ret, _, err := dialogBox.Call(uintptr(w32.GetModuleHandle("")), uintptr(unsafe.Pointer(&buf[0])), 0, restartCallback, id)
	if int32(ret) == -1 {
		log.Printf("restart dialog: %v", err)
	}
}

func restartDialogProc(hwnd w32.HWND, msg uint32, wp, lp uintptr) uintptr {
	if msg == w32.WM_INITDIALOG {
		w32.SetWindowLongPtr(hwnd, w32.GWLP_USERDATA, lp)
		w32.SetTimer(hwnd, 1, 100, 0)
		return 1
	}
	v, ok := restartDialogs.Load(w32.GetWindowLongPtr(hwnd, w32.GWLP_USERDATA))
	if !ok {
		return 0
	}
	d := v.(*restartDialog)
	switch msg {
	case w32.WM_TIMER:
		select {
		case <-d.done:
			w32.KillTimer(hwnd, 1)
			w32.EndDialog(hwnd, 1)
			return 1
		default:
		}
		elapsed := time.Since(d.start)
		if status := d.status(elapsed); status != d.last {
			w32.SetWindowText(w32.GetDlgItem(hwnd, restartText), status)
			d.last = status
		}
		if elapsed >= restartBudget {
			button := w32.GetDlgItem(hwnd, restartForce)
			if w32.GetWindowLongPtr(button, w32.GWL_STYLE)&w32.WS_VISIBLE == 0 {
				w32.ShowWindow(button, w32.SW_SHOW)
			}
			w32.EnableWindow(button, restartPhase(d.phase.Load()) != stoppingOld)
		}
		return 1
	case w32.WM_CLOSE:
		w32.ShowWindow(hwnd, w32.SW_MINIMIZE)
		return 1
	case w32.WM_COMMAND:
		switch uint16(wp) {
		case restartMinimize, 2: // Escape minimizes without abandoning the replacement.
			w32.ShowWindow(hwnd, w32.SW_MINIMIZE)
		case restartForce:
			if time.Since(d.start) >= restartBudget && restartPhase(d.phase.Load()) != stoppingOld {
				d.phase.Store(int32(stoppingOld))
				w32.EnableWindow(w32.GetDlgItem(hwnd, restartForce), false)
				select {
				case d.force <- struct{}{}:
				case <-d.done:
				}
			}
		}
		return 1
	}
	return 0
}
