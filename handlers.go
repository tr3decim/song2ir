package main

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxUploadBytes = 512 << 20

func parseMultipartLimited(w http.ResponseWriter, r *http.Request) (int, string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return http.StatusRequestEntityTooLarge, "upload exceeds 512 MB limit"
		}
		return http.StatusBadRequest, "invalid multipart form: " + err.Error()
	}
	return 0, ""
}

func safeExt(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if len(ext) > 10 {
		return ""
	}
	for _, r := range ext {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' {
			continue
		}
		return ""
	}
	return ext
}

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if status, msg := parseMultipartLimited(w, r); status != 0 {
		writeErr(w, status, msg)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing file field: "+err.Error())
		return
	}
	defer file.Close()
	if err := os.MkdirAll(a.dataDir, 0755); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmp, err := os.CreateTemp(a.dataDir, "upload-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	hasher := sha1.New()
	size, err := io.Copy(io.MultiWriter(tmp, hasher), file)
	closeErr := tmp.Close()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "upload failed: "+err.Error())
		return
	}
	if closeErr != nil {
		writeErr(w, http.StatusInternalServerError, closeErr.Error())
		return
	}
	hashHex := hex.EncodeToString(hasher.Sum(nil))[:8]
	id := projectIDForUpload(hdr.Filename, hashHex)
	dir, err := a.ensureProject(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dest := filepath.Join(dir, "input"+safeExt(hdr.Filename))
	os.Remove(dest)
	if err := os.Rename(tmpName, dest); err != nil {
		if err := copyFile(tmpName, dest); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		os.Remove(tmpName)
	}
	a.setActive(id)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"project": id,
		"path":    dest,
		"name":    hdr.Filename,
		"size":    size,
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (a *App) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Path    string `json:"path"`
		Channel string `json:"channel"`
		Project string `json:"project"`
		Force   bool   `json:"force"`
		Async   bool   `json:"async"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if req.Channel == "" {
		req.Channel = "side"
	}
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	switch req.Channel {
	case "side", "mid", "left", "right":
	default:
		writeErr(w, http.StatusBadRequest, "channel must be side, mid, left or right")
		return
	}
	path := expandHome(strings.TrimSpace(req.Path))
	project := ""
	if strings.TrimSpace(req.Project) != "" {
		project = sanitizeID(req.Project)
	}
	if path == "" && project != "" {
		if spec, err := a.readSpectrum(project); err == nil {
			path = spec.Source
		}
	}
	if path == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	if project == "" {
		id, abs, err := projectIDForPath(path)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		project = id
		path = abs
	} else {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if _, err := a.ensureProject(project); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if !req.Force {
		if spec, err := a.readSpectrum(project); err == nil && spec.Source == path && (spec.Channel == req.Channel || (req.Channel == "side" && spec.Channel == "mid" && spec.RequestedChannel == "side")) {
			a.setActive(project)
			writeJSON(w, http.StatusOK, AnalyzeResponse{Project: project, Cached: true, Note: spec.Note, Spectrum: spec})
			return
		}
	}
	if req.Async {
		jobID := a.nextJobID()
		a.pruneJobs()
		a.jobsMu.Lock()
		a.jobs[jobID] = &AnalyzeJob{ID: jobID, Project: project, Phase: "decoding", Created: time.Now()}
		a.jobsMu.Unlock()
		go a.runAnalyzeJob(jobID, project, path, req.Channel)
		writeJSON(w, http.StatusAccepted, map[string]interface{}{"jobId": jobID, "project": project, "async": true})
		return
	}
	resp, err := a.analyzeNow(project, path, req.Channel, nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) analyzeNow(project, path, channel string, progress func(int, int)) (*AnalyzeResponse, error) {
	spec, err := analyzeFile(path, channel, a.ffmpeg, progress)
	if err != nil {
		return nil, err
	}
	if err := a.writeSpectrum(project, spec); err != nil {
		return nil, err
	}
	a.setActive(project)
	return &AnalyzeResponse{Project: project, Cached: false, Note: spec.Note, Spectrum: spec}, nil
}

func (a *App) runAnalyzeJob(jobID, project, path, channel string) {
	a.jobUpdate(jobID, func(j *AnalyzeJob) {
		j.Phase = "analyzing"
	})
	resp, err := a.analyzeNow(project, path, channel, func(done, total int) {
		a.jobUpdate(jobID, func(j *AnalyzeJob) {
			j.WindowsProcessed = done
			j.TotalWindows = total
		})
	})
	a.jobUpdate(jobID, func(j *AnalyzeJob) {
		j.Done = true
		if err != nil {
			j.Phase = "error"
			j.Error = err.Error()
			return
		}
		j.Phase = "done"
		j.Result = resp
	})
}

func (a *App) handleAnalyzeStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	id := r.URL.Query().Get("job")
	if id == "" {
		id = r.URL.Query().Get("id")
	}
	job, ok := a.jobGet(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (a *App) handleSpectrum(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	project := a.projectFromQuery(r)
	if project == "" {
		writeErr(w, http.StatusNotFound, "no active project")
		return
	}
	spec, err := a.readSpectrum(project)
	if err != nil {
		writeErr(w, http.StatusNotFound, "spectrum not found for project "+project)
		return
	}
	hist, _ := a.listHistory(project)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"project":       project,
		"spectrum":      spec,
		"history":       hist,
		"bandSemantics": bandSemanticsNote,
	})
}

func (a *App) handleShape(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	req := struct {
		Project string     `json:"project"`
		Params  ToneParams `json:"params"`
	}{Params: DefaultTone()}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := validateTone(req.Params); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid tone params: "+err.Error())
		return
	}
	project := strings.TrimSpace(req.Project)
	if project == "" {
		project = strings.TrimSpace(a.getActive())
	}
	if project == "" {
		writeErr(w, http.StatusBadRequest, "project is required")
		return
	}
	project = sanitizeID(project)
	spec, err := a.readSpectrum(project)
	if err != nil {
		writeErr(w, http.StatusNotFound, "spectrum not found for project "+project)
		return
	}
	p := normalizeTone(req.Params)
	freqs, db := shapedCurvePoints(spec.Bands, spec.Centers, p, 160)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"project": project,
		"freqs":   freqs,
		"db":      db,
	})
}

func uniqueWavName(dir, base string) string {
	name := base + ".wav"
	if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
		return name
	}
	for i := 1; i < 10000; i++ {
		candidate := fmt.Sprintf("%s-%d.wav", base, i)
		if _, err := os.Stat(filepath.Join(dir, candidate)); os.IsNotExist(err) {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d.wav", base, time.Now().UnixNano())
}

func encodeWAVAtomic(samples []float64, dir, finalName, ffmpegPath string) error {
	tmp, err := os.CreateTemp(dir, "synth-*.wav")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	tmp.Close()
	if err := encodeWAVFFmpeg(samples, tmpName, ffmpegPath); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, filepath.Join(dir, finalName)); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func (a *App) handleSynth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	req := struct {
		Project  string     `json:"project"`
		Params   ToneParams `json:"params"`
		Name     string     `json:"name"`
		Live     bool       `json:"live"`
		LengthMs *float64   `json:"lengthMs"`
		FadeMs   *float64   `json:"fadeMs"`
	}{Params: DefaultTone()}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := validateTone(req.Params); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid tone params: "+err.Error())
		return
	}
	project := strings.TrimSpace(req.Project)
	if project == "" {
		project = a.getActive()
	}
	if strings.TrimSpace(project) == "" {
		writeErr(w, http.StatusBadRequest, "project is required")
		return
	}
	project = sanitizeID(project)
	spec, err := a.readSpectrum(project)
	if err != nil {
		writeErr(w, http.StatusNotFound, "spectrum not found for project "+project)
		return
	}
	p := normalizeTone(req.Params)
	lengthMs := float64(defaultLengthMs)
	if req.LengthMs != nil {
		lengthMs = *req.LengthMs
	}
	fadeMs := float64(defaultFadeMs)
	if req.FadeMs != nil {
		fadeMs = *req.FadeMs
	}
	maxLengthMs := float64(synthFFT) / float64(sampleRate) * 1000
	if !isFinite(lengthMs) || lengthMs <= 0 || lengthMs > maxLengthMs {
		writeErr(w, http.StatusBadRequest, "lengthMs out of range")
		return
	}
	if !isFinite(fadeMs) || fadeMs < 0 {
		writeErr(w, http.StatusBadRequest, "fadeMs out of range")
		return
	}
	samples, ver, err := synthesizeIR(spec.Bands, spec.Centers, p, lengthMs, fadeMs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	dir := a.projectDir(project)
	filename := ""
	if req.Live {
		a.liveMu.Lock()
		err = encodeWAVAtomic(samples, dir, "live.wav", a.ffmpeg)
		a.liveMu.Unlock()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		filename = "live.wav"
	} else {
		base := sanitizeID(req.Name)
		if base == "project" || base == "" {
			base = "ir"
		}
		filename = uniqueWavName(dir, time.Now().Format("20060102-150405")+"_"+base)
		if err := encodeWAVAtomic(samples, dir, filename, a.ffmpeg); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	a.setActive(project)
	meas := samples
	measRate := sampleRate
	if decoded, r, decErr := readWAVMono(filepath.Join(dir, filename)); decErr == nil && len(decoded) > 0 {
		meas = decoded
		measRate = r
	}
	bands, centers, peakDB, rmsDB := measureBands(meas, measRate)
	table := bandTableRel(bands, centers)
	wavURL := "/api/wav/" + url.PathEscape(filename) + "?project=" + url.QueryEscape(project)
	if req.Live {
		wavURL += fmt.Sprintf("&t=%d", time.Now().UnixNano())
	}
	effLengthMs := float64(ver.LengthSamples) * 1000 / float64(sampleRate)
	effFadeMs := float64(ver.FadeSamples) * 1000 / float64(sampleRate)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"project":       project,
		"wav":           filename,
		"url":           wavURL,
		"live":          req.Live,
		"bandTable":     table,
		"tableNames":    tableNames,
		"bandSemantics": bandSemanticsNote,
		"peakDb":        peakDB,
		"rmsDb":         rmsDB,
		"verification":  ver,
		"params":        p,
		"lengthMs":      effLengthMs,
		"fadeMs":        effFadeMs,
		"lengthSamples": ver.LengthSamples,
		"fadeSamples":   ver.FadeSamples,
		"samples":       len(samples),
	})
}

func (a *App) handleWav(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	project := a.projectFromQuery(r)
	if project == "" {
		writeErr(w, http.StatusNotFound, "project is required")
		return
	}
	file := strings.TrimPrefix(r.URL.Path, "/api/wav/")
	if file == "" || file != filepath.Base(file) || strings.Contains(file, "..") || !strings.HasSuffix(strings.ToLower(file), ".wav") {
		writeErr(w, http.StatusBadRequest, "invalid file name")
		return
	}
	path := filepath.Join(a.projectDir(project), file)
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "wav not found")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	} else {
		w.Header().Set("Content-Disposition", `inline; filename="`+file+`"`)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (a *App) handleHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	project := a.projectFromQuery(r)
	if project == "" {
		writeErr(w, http.StatusBadRequest, "project is required")
		return
	}
	hist, err := a.listHistory(project)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"project": project, "history": hist})
}

func (a *App) handlePresets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		builtin, err := a.loadBuiltinPresets()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		user, err := a.loadUserPresets()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"builtin": builtin, "user": user})
	case http.MethodPost:
		req := struct {
			Name   string     `json:"name"`
			Params ToneParams `json:"params"`
		}{Params: DefaultTone()}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return
		}
		if err := validateTone(req.Params); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid tone params: "+err.Error())
			return
		}
		if err := a.saveUserPreset(req.Name, req.Params); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		user, err := a.loadUserPresets()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "user": user})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
	}
}

func (a *App) handleCompare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	project := a.projectFromQuery(r)
	if project == "" {
		writeErr(w, http.StatusBadRequest, "project is required")
		return
	}
	param := strings.TrimSpace(r.URL.Query().Get("files"))
	var files []string
	if param != "" {
		for _, f := range strings.Split(param, ",") {
			f = strings.TrimSpace(f)
			if f != "" {
				files = append(files, f)
			}
		}
	} else {
		hist, err := a.listHistory(project)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, h := range hist {
			files = append(files, h.Name)
		}
	}
	items := make([]map[string]interface{}, 0, len(files))
	var centers []float64
	for _, file := range files {
		if file != filepath.Base(file) || strings.Contains(file, "..") || !strings.HasSuffix(strings.ToLower(file), ".wav") {
			writeErr(w, http.StatusBadRequest, "invalid file name: "+file)
			return
		}
		path := filepath.Join(a.projectDir(project), file)
		samples, rate, err := loadAudioMono(path, a.ffmpeg)
		if err != nil || len(samples) == 0 {
			if err == nil {
				err = errors.New("empty audio")
			}
			writeErr(w, http.StatusBadRequest, "cannot read "+file+": "+err.Error())
			return
		}
		bands, c, peakDB, rmsDB := measureBands(samples, rate)
		centers = c
		table := bandTableRel(bands, c)
		ref := interpCurveDB(bands, c, tableFreqs[0])
		curve := make([]float64, bandCount)
		for i := range bands {
			curve[i] = bands[i] - ref
		}
		items = append(items, map[string]interface{}{
			"name":   file,
			"url":    "/api/wav/" + url.PathEscape(file) + "?project=" + url.QueryEscape(project),
			"peakDb": peakDB,
			"rmsDb":  rmsDB,
			"table":  table,
			"curve":  curve,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"project":       project,
		"tableNames":    tableNames,
		"bandSemantics": bandSemanticsNote,
		"centers":       centers,
		"items":         items,
	})
}

func demoInfo(regenerated bool, urlSuffix string) map[string]interface{} {
	files := make([]string, len(demoVariants))
	urls := make(map[string]string, len(demoVariants))
	for i, v := range demoVariants {
		files[i] = v.file
		urls[v.name] = "/api/audio/" + v.file + urlSuffix
	}
	return map[string]interface{}{
		"url":         "/api/audio/" + demoVariantFile("dist") + urlSuffix,
		"urls":        urls,
		"files":       files,
		"name":        demoVariantFile("dist"),
		"sampleRate":  sampleRate,
		"channels":    1,
		"bpm":         demoBPM,
		"beats":       demoBeats,
		"loop":        true,
		"regenerated": regenerated,
	}
}

func (a *App) handleDemoRiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST required")
		return
	}
	force := r.Method == http.MethodPost
	paths, generated, err := ensureDemoRiffs(a.dataDir, force)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	samples, _, err := readWAVMono(paths[len(paths)-1])
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	info := demoInfo(generated, "")
	info["duration"] = demoDuration(len(samples))
	info["samples"] = len(samples)
	if generated || force {
		suffix := fmt.Sprintf("?t=%d", time.Now().UnixNano())
		urls := make(map[string]string, len(demoVariants))
		for _, v := range demoVariants {
			urls[v.name] = "/api/audio/" + v.file + suffix
		}
		info["urls"] = urls
		info["url"] = "/api/audio/" + demoVariantFile("dist") + suffix
	}
	writeJSON(w, http.StatusOK, info)
}

func (a *App) handleDemoFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if status, msg := parseMultipartLimited(w, r); status != 0 {
		writeErr(w, status, msg)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "missing file field: "+err.Error())
		return
	}
	defer file.Close()
	if err := os.MkdirAll(a.dataDir, 0755); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmp, err := os.CreateTemp(a.dataDir, "demo-upload-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	samples, err := decodeMono48(tmpName, a.ffmpeg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "decode failed: "+err.Error())
		return
	}
	if len(samples) == 0 {
		writeErr(w, http.StatusBadRequest, "decoded audio is empty")
		return
	}
	if len(samples) > 30*60*sampleRate {
		writeErr(w, http.StatusBadRequest, "audio is longer than 30 minutes")
		return
	}
	demoMu.Lock()
	outFile, err := os.CreateTemp(a.dataDir, "custom-*.wav")
	if err != nil {
		demoMu.Unlock()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	outTmp := outFile.Name()
	outFile.Close()
	err = writeWAV24(samples, outTmp)
	if err == nil {
		err = os.Rename(outTmp, demoCustomPath(a.dataDir))
	}
	demoMu.Unlock()
	if err != nil {
		os.Remove(outTmp)
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"url":        "/api/audio/" + customName + fmt.Sprintf("?t=%d", time.Now().UnixNano()),
		"name":       hdr.Filename,
		"duration":   demoDuration(len(samples)),
		"samples":    len(samples),
		"sampleRate": sampleRate,
		"channels":   1,
		"loop":       true,
	})
}

func (a *App) handleAudio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	file := strings.TrimPrefix(r.URL.Path, "/api/audio/")
	_, isDemo := demoVariantByFile(file)
	if !isDemo && file != customName {
		writeErr(w, http.StatusNotFound, "audio not found")
		return
	}
	if isDemo {
		if _, _, err := ensureDemoRiffs(a.dataDir, false); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	path := filepath.Join(a.dataDir, file)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "audio not found")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	active := a.getActive()
	resp := map[string]interface{}{"active": active}
	if active != "" {
		if spec, err := a.readSpectrum(active); err == nil {
			resp["spectrum"] = spec
			hist, _ := a.listHistory(active)
			resp["history"] = hist
		}
	}
	builtin, err := a.loadBuiltinPresets()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	user, err := a.loadUserPresets()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp["presets"] = map[string]interface{}{"builtin": builtin, "user": user}
	resp["bandSemantics"] = bandSemanticsNote
	demo := demoInfo(false, "")
	if paths, _, err := ensureDemoRiffs(a.dataDir, false); err == nil && len(paths) > 0 {
		if samples, _, err := readWAVMono(paths[len(paths)-1]); err == nil {
			demo["duration"] = demoDuration(len(samples))
			demo["samples"] = len(samples)
		}
	}
	resp["demo"] = demo
	writeJSON(w, http.StatusOK, resp)
}
