package main

import "embed"

//go:embed assets/demo-clean.wav
//go:embed assets/demo-overdrive.wav
//go:embed assets/demo-dist.wav
var demoAssetFS embed.FS
