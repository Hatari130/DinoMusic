package main

import (
	"log"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func main() {
	// 将所有日志（含 go-webview2 内部日志）及底层 stderr 写入 %AppData%\DinoMusic\
	logPath := filepath.Join(getAppDataDir(), "app.log")
	if lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		log.SetOutput(lf)
		defer lf.Close()
	}
	errPath := filepath.Join(getAppDataDir(), "stderr.log")
	if ef, err := os.OpenFile(errPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(ef.Fd()))
		os.Stderr = ef
		defer ef.Close()
	}
	log.Println("DinoMusic starting...")

	// 单实例保护
	mutexName, _ := syscall.UTF16PtrFromString("DinoMusic_SingleInstance_Mutex_v1")
	hMutex, err := windows.CreateMutex(nil, true, mutexName)
	if err == windows.ERROR_ALREADY_EXISTS {
		log.Println("Another instance is already running, exiting.")
		if hMutex != 0 {
			_ = windows.CloseHandle(hMutex)
		}
		return
	}
	if hMutex != 0 {
		defer windows.CloseHandle(hMutex)
	}

	store := NewAppStateStore()
	bili := NewBiliAPIClient()
	go bili.Warmup()

	srv, err := StartLocalHTTPServer(bili, store)
	if err != nil {
		log.Printf("StartLocalHTTPServer failed: %v", err)
		return
	}
	defer srv.Close()
	log.Printf("Local HTTP server listening on %s", srv.BaseURL())

	RunWin32Shell(srv.BaseURL())
	log.Println("DinoMusic exited cleanly.")
}
