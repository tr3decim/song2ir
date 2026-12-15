package main

import "embed"

//go:embed assets/demo-clean.wav
//go:embed assets/demo-dist-take.wav
var demoAssetFS embed.FS
