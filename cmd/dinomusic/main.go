package main

import (
	"log"
	"os"
	"path/filepath"
	"syscall"

	dinomusic "github.com/Hatari130/DinoMusic"
	"github.com/Hatari130/DinoMusic/internal/bili"
	"github.com/Hatari130/DinoMusic/internal/server"
	"github.com/Hatari130/DinoMusic/internal/storage"
	"github.com/Hatari130/DinoMusic/internal/ui"
	"golang.org/x/sys/windows"
)

func main() {
	appDir := storage.AppDataDir()

	logPath := filepath.Join(appDir, "app.log")
	if lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		log.SetOutput(lf)
		defer lf.Close()
	}
	errPath := filepath.Join(appDir, "stderr.log")
	if ef, err := os.OpenFile(errPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(ef.Fd()))
		os.Stderr = ef
		defer ef.Close()
	}
	log.Println("DinoMusic starting...")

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

	store := storage.NewStore()
	biliClient := bili.NewClient()
	go biliClient.Warmup()

	srv, err := server.Start(biliClient, store, dinomusic.WebFS)
	if err != nil {
		log.Printf("StartLocalHTTPServer failed: %v", err)
		return
	}
	defer srv.Close()
	log.Printf("Local HTTP server listening on %s", srv.BaseURL())

	ui.Run(srv.BaseURL(), appDir, dinomusic.DinoIdleICO, dinomusic.DinoPlayingICO)
	log.Println("DinoMusic exited cleanly.")
}
