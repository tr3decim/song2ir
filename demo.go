package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	demoVersion     = 11
	demoVersionFile = "demo-riff.ver"
	customName      = "demo-custom.wav"
)

type demoVariant struct {
	name  string
	file  string
	asset string
}

var demoVariants = []demoVariant{
	{name: "clean", file: "demo-clean.wav", asset: "assets/demo-clean.wav"},
	{name: "overdrive", file: "demo-overdrive.wav", asset: "assets/demo-overdrive.wav"},
	{name: "dist", file: "demo-dist.wav", asset: "assets/demo-dist.wav"},
}

var demoMu sync.Mutex

var (
	demoAssetSamples  int
	demoAssetDuration float64
)

func init() {
	data, err := demoAssetFS.ReadFile("assets/demo-dist.wav")
	if err != nil {
		return
	}
	samples, _, err := parseWAVMono(data)
	if err != nil {
		return
	}
	demoAssetSamples = len(samples)
	demoAssetDuration = demoDuration(len(samples))
}

func demoVariantByName(name string) (demoVariant, bool) {
	for _, v := range demoVariants {
		if v.name == name {
			return v, true
		}
	}
	return demoVariant{}, false
}

func demoVariantByFile(file string) (demoVariant, bool) {
	for _, v := range demoVariants {
		if v.file == file {
			return v, true
		}
	}
	return demoVariant{}, false
}

func demoVariantFile(name string) string {
	if v, ok := demoVariantByName(name); ok {
		return v.file
	}
	return demoVariants[len(demoVariants)-1].file
}

func demoVersionPath(dataDir string) string {
	return filepath.Join(dataDir, demoVersionFile)
}

func demoCustomPath(dataDir string) string {
	return filepath.Join(dataDir, customName)
}

func demoVersionCurrent(dataDir string) bool {
	b, err := os.ReadFile(demoVersionPath(dataDir))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(b)) == strconv.Itoa(demoVersion)
}

func ensureDemoRiffs(dataDir string, force bool) ([]string, bool, error) {
	demoMu.Lock()
	defer demoMu.Unlock()
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, false, err
	}
	paths := make([]string, len(demoVariants))
	for i, v := range demoVariants {
		paths[i] = filepath.Join(dataDir, v.file)
	}
	need := force
	if !need {
		if !demoVersionCurrent(dataDir) {
			need = true
		} else {
			for _, p := range paths {
				if st, err := os.Stat(p); err != nil || st.Size() <= 44 {
					need = true
					break
				}
			}
		}
	}
	if !need {
		return paths, false, nil
	}
	for i, v := range demoVariants {
		data, err := demoAssetFS.ReadFile(v.asset)
		if err != nil {
			return nil, false, err
		}
		if len(data) <= 44 {
			return nil, false, errors.New("demo asset invalid")
		}
		if err := os.WriteFile(paths[i], data, 0644); err != nil {
			return nil, false, err
		}
	}
	if err := os.WriteFile(demoVersionPath(dataDir), []byte(strconv.Itoa(demoVersion)+"\n"), 0644); err != nil {
		return nil, false, err
	}
	return paths, true, nil
}

func demoDuration(samples int) float64 {
	return float64(samples) / float64(sampleRate)
}
