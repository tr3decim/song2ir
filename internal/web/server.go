package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"song2ir/internal/core"
)

type AnalyzeJob struct {
	ID               string           `json:"id"`
	Project          string           `json:"project"`
	Phase            string           `json:"phase"`
	WindowsProcessed int              `json:"windowsProcessed"`
	TotalWindows     int              `json:"totalWindows"`
	Done             bool             `json:"done"`
	Error            string           `json:"error,omitempty"`
	Result           *AnalyzeResponse `json:"result,omitempty"`
	Created          time.Time        `json:"-"`
}

type AnalyzeResponse struct {
	Project  string         `json:"project"`
	Cached   bool           `json:"cached"`
	Note     string         `json:"note,omitempty"`
	Spectrum *core.Spectrum `json:"spectrum"`
}

type App struct {
	dataDir  string
	ffmpeg   string
	mu       sync.RWMutex
	active   string
	jobsMu   sync.Mutex
	jobs     map[string]*AnalyzeJob
	liveMu   sync.Mutex
	presetMu sync.Mutex
	jobSeq   uint64
}

func NewApp(dataDir, ffmpeg string) *App {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	os.MkdirAll(dataDir, 0755)
	return &App{dataDir: dataDir, ffmpeg: ffmpeg, jobs: make(map[string]*AnalyzeJob)}
}

func (a *App) SetActive(id string) {
	a.mu.Lock()
	a.active = id
	a.mu.Unlock()
}

func (a *App) getActive() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.active
}

func (a *App) nextJobID() string {
	n := atomic.AddUint64(&a.jobSeq, 1)
	return fmt.Sprintf("job-%d-%d", time.Now().UnixNano(), n)
}

func isLocalOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Hostname()
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func localOriginOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if !isLocalOrigin(r.Header.Get("Origin")) {
				writeErr(w, http.StatusForbidden, "cross-origin request rejected")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) pruneJobs() {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	now := time.Now()
	for id, j := range a.jobs {
		if j.Done && now.Sub(j.Created) > 10*time.Minute {
			delete(a.jobs, id)
		}
	}
	if len(a.jobs) > 128 {
		ids := make([]string, 0, len(a.jobs))
		for id, j := range a.jobs {
			if j.Done {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool {
			return a.jobs[ids[i]].Created.Before(a.jobs[ids[j]].Created)
		})
		for _, id := range ids {
			if len(a.jobs) <= 64 {
				break
			}
			delete(a.jobs, id)
		}
	}
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/upload", a.handleUpload)
	mux.HandleFunc("/api/analyze", a.handleAnalyze)
	mux.HandleFunc("/api/analyze/status", a.handleAnalyzeStatus)
	mux.HandleFunc("/api/spectrum", a.handleSpectrum)
	mux.HandleFunc("/api/shape", a.handleShape)
	mux.HandleFunc("/api/synth", a.handleSynth)
	mux.HandleFunc("/api/wav/", a.handleWav)
	mux.HandleFunc("/api/history", a.handleHistory)
	mux.HandleFunc("/api/presets", a.handlePresets)
	mux.HandleFunc("/api/compare", a.handleCompare)
	mux.HandleFunc("/api/demo-riff", a.handleDemoRiff)
	mux.HandleFunc("/api/demo-file", a.handleDemoFile)
	mux.HandleFunc("/api/audio/", a.handleAudio)
	mux.HandleFunc("/api/state", a.handleState)
	mux.Handle("/", a.uiHandler())
	return localOriginOnly(mux)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("{\"error\":\"json encode failed\"}\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(data)
	w.Write([]byte("\n"))
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, v interface{}) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20))
	return dec.Decode(v)
}

func (a *App) projectFromQuery(r *http.Request) string {
	id := strings.TrimSpace(r.URL.Query().Get("project"))
	if id == "" {
		id = strings.TrimSpace(a.getActive())
	}
	if id == "" {
		return ""
	}
	return sanitizeID(id)
}

func (a *App) jobUpdate(id string, fn func(*AnalyzeJob)) {
	a.jobsMu.Lock()
	if j, ok := a.jobs[id]; ok {
		fn(j)
	}
	a.jobsMu.Unlock()
}

func (a *App) jobGet(id string) (AnalyzeJob, bool) {
	a.jobsMu.Lock()
	defer a.jobsMu.Unlock()
	j, ok := a.jobs[id]
	if !ok {
		return AnalyzeJob{}, false
	}
	return *j, true
}
