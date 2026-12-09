package dinomusic

import "embed"

//go:embed web/*
var WebFS embed.FS

//go:embed assets/dino_idle.ico
var DinoIdleICO []byte

//go:embed assets/dino_playing.ico
var DinoPlayingICO []byte
