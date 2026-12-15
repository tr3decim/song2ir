package web

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"song2ir/internal/core"
)

type IRFile struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		home, err := os.UserHomeDir()
		if err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func writeFileAtomic(dir, pattern, target string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	f.Chmod(perm)
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func DefaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "song2ir-data"
	}
	return filepath.Join(home, "song2ir-data")
}

func sanitizeID(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "project"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		out = "project"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func shortHash(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:4])
}

func projectIDForPath(path string) (string, string, error) {
	abs, err := filepath.Abs(ExpandHome(path))
	if err != nil {
		return "", "", err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", "", err
	}
	base := strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
	key := abs + "|" + st.ModTime().UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(st.Size(), 10)
	id := sanitizeID(base) + "-" + shortHash(key)
	return id, abs, nil
}

func projectIDForUpload(name, contentHash string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	return sanitizeID(base) + "-" + contentHash
}

func (a *App) projectsDir() string {
	return filepath.Join(a.dataDir, "projects")
}

func (a *App) projectDir(id string) string {
	return filepath.Join(a.projectsDir(), sanitizeID(id))
}

func (a *App) spectrumPath(id string) string {
	return filepath.Join(a.projectDir(id), "spectrum.json")
}

func (a *App) ensureProject(id string) (string, error) {
	dir := a.projectDir(id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

func (a *App) writeSpectrum(id string, spec *core.Spectrum) error {
	if _, err := a.ensureProject(id); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(a.projectDir(id), "spectrum-*.tmp", a.spectrumPath(id), raw, 0644)
}

func (a *App) readSpectrum(id string) (*core.Spectrum, error) {
	raw, err := os.ReadFile(a.spectrumPath(id))
	if err != nil {
		return nil, err
	}
	var spec core.Spectrum
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	if len(spec.Bands) != core.BandCount {
		return nil, errors.New("invalid spectrum band count")
	}
	if len(spec.Centers) != core.BandCount {
		spec.Centers = core.BandCenters(core.BandEdges())
	}
	return &spec, nil
}

func (a *App) listHistory(id string) ([]IRFile, error) {
	dir := a.projectDir(id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []IRFile{}, nil
		}
		return nil, err
	}
	out := make([]IRFile, 0)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".wav") || name == "live.wav" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, IRFile{Name: name, Size: info.Size(), ModTime: info.ModTime().Format(time.RFC3339)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModTime == out[j].ModTime {
			return out[i].Name > out[j].Name
		}
		return out[i].ModTime > out[j].ModTime
	})
	return out, nil
}

func (a *App) builtinPresetsPath() string {
	return filepath.Join(a.dataDir, "presets.builtin.json")
}

func (a *App) userPresetsPath() string {
	return filepath.Join(a.dataDir, "presets.json")
}

func (a *App) EnsureBuiltinPresets() error {
	if err := os.MkdirAll(a.dataDir, 0755); err != nil {
		return err
	}
	path := a.builtinPresetsPath()
	valid := false
	if st, err := os.Stat(path); err == nil && st.Size() > 2 {
		if raw, err := os.ReadFile(path); err == nil {
			var out []core.Preset
			if err := json.Unmarshal(raw, &out); err == nil && len(out) > 0 {
				valid = true
			}
		}
	}
	if valid {
		return nil
	}
	raw, err := json.MarshalIndent(core.BuiltinPresets(), "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(a.dataDir, "builtin-*.tmp", path, raw, 0644)
}

func (a *App) loadBuiltinPresets() ([]core.Preset, error) {
	if err := a.EnsureBuiltinPresets(); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(a.builtinPresetsPath())
	if err != nil {
		return nil, err
	}
	var out []core.Preset
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Params = core.NormalizeTone(out[i].Params)
	}
	return out, nil
}

func (a *App) loadUserPresets() ([]core.Preset, error) {
	raw, err := os.ReadFile(a.userPresetsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []core.Preset{}, nil
		}
		return nil, err
	}
	var out []core.Preset
	if err := json.Unmarshal(raw, &out); err != nil {
		path := a.userPresetsPath()
		corrupt := path + ".corrupt"
		os.Remove(corrupt)
		os.Rename(path, corrupt)
		return []core.Preset{}, nil
	}
	if out == nil {
		out = []core.Preset{}
	}
	for i := range out {
		out[i].Params = core.NormalizeTone(out[i].Params)
	}
	return out, nil
}

func (a *App) saveUserPreset(name string, params core.ToneParams) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("preset name is required")
	}
	a.presetMu.Lock()
	defer a.presetMu.Unlock()
	if err := os.MkdirAll(a.dataDir, 0755); err != nil {
		return err
	}
	presets, err := a.loadUserPresets()
	if err != nil {
		return err
	}
	params = core.NormalizeTone(params)
	found := false
	for i := range presets {
		if strings.EqualFold(presets[i].Name, name) {
			presets[i] = core.Preset{Name: name, Params: params}
			found = true
			break
		}
	}
	if !found {
		presets = append(presets, core.Preset{Name: name, Params: params})
	}
	raw, err := json.MarshalIndent(presets, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(a.dataDir, "presets-*.tmp", a.userPresetsPath(), raw, 0644)
}

func (a *App) ResolveProjectName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("project name is required")
	}
	if _, err := os.Stat(filepath.Join(a.projectDir(name), "spectrum.json")); err == nil {
		return sanitizeID(name), nil
	}
	entries, err := os.ReadDir(a.projectsDir())
	if err != nil {
		return "", err
	}
	lower := strings.ToLower(name)
	var prefixMatches []string
	var containsMatches []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(strings.ToLower(n), lower) {
			prefixMatches = append(prefixMatches, n)
		} else if strings.Contains(strings.ToLower(n), lower) {
			containsMatches = append(containsMatches, n)
		}
	}
	if len(prefixMatches) == 1 {
		return prefixMatches[0], nil
	}
	if len(prefixMatches) > 1 {
		return "", errors.New("ambiguous project name: " + name)
	}
	if len(containsMatches) == 1 {
		return containsMatches[0], nil
	}
	return "", errors.New("project not found: " + name)
}
