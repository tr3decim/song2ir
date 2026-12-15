package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"song2ir/internal/core"
	"song2ir/internal/web"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "selftest":
			os.Exit(runSelftest())
		case "compare":
			os.Exit(runCompare(args[1:]))
		}
	}
	fs := flag.NewFlagSet("song2ir", flag.ExitOnError)
	port := fs.Int("port", 8080, "HTTP port on 127.0.0.1")
	data := fs.String("data", web.DefaultDataDir(), "data directory")
	noBrowser := fs.Bool("no-browser", false, "do not open the browser")
	open := fs.String("open", "", "open an existing project by name or id")
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "ffmpeg executable")
	fs.Parse(args)
	dataDir := web.ExpandHome(*data)
	app := web.NewApp(dataDir, *ffmpeg)
	if *open != "" {
		id, err := app.ResolveProjectName(*open)
		if err != nil {
			log.Printf("open project failed: %v", err)
		} else {
			app.SetActive(id)
			log.Printf("opened project: %s", id)
		}
	}
	if err := app.EnsureBuiltinPresets(); err != nil {
		log.Printf("builtin presets: %v", err)
	}
	if paths, generated, err := core.EnsureDemoRiffs(dataDir, false); err != nil {
		log.Printf("demo riff: %v", err)
	} else if generated {
		log.Printf("generated demo riffs: %d files in %s", len(paths), dataDir)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}
	url := fmt.Sprintf("http://%s/", addr)
	fmt.Println(url)
	srv := &http.Server{Handler: app.Routes()}
	if !*noBrowser {
		go func() {
			time.Sleep(50 * time.Millisecond)
			name, err := web.OpenBrowser(url)
			if err != nil {
				log.Printf("browser auto-open failed: %v", err)
			} else {
				log.Printf("opened browser: %s", name)
			}
		}()
	}
	log.Printf("song2ir listening on %s data=%s", url, dataDir)
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func runSelftest() int {
	failed := false
	plan := core.NewFFT(core.SynthFFT)
	rng := rand.New(rand.NewSource(42))
	orig := make([]complex128, core.SynthFFT)
	for i := range orig {
		orig[i] = complex(rng.Float64()*2-1, rng.Float64()*2-1)
	}
	work := append([]complex128(nil), orig...)
	plan.Forward(work)
	plan.Inverse(work)
	roundErr := 0.0
	for i := range orig {
		e := math.Hypot(real(work[i])-real(orig[i]), imag(work[i])-imag(orig[i]))
		if e > roundErr {
			roundErr = e
		}
	}
	fmt.Printf("fft roundtrip N=%d max_err=%.3e (limit 1e-12) %s\n", core.SynthFFT, roundErr, passFail(roundErr < 1e-12))
	if roundErr >= 1e-12 {
		failed = true
	}
	centers := core.BandCenters(core.BandEdges())
	flat := make([]float64, core.BandCount)
	p := core.ToneParams{
		HPFHz:          0,
		HPFSlope:       12,
		LPFHz:          0,
		LPFSlope:       24,
		LowShelfFreq:   0,
		LowShelfGain:   0,
		Bells:          core.DefaultBells(),
		TiltDBPerOct:   6,
		TiltStart:      1000,
		HighShelfFreq:  0,
		HighShelfGain:  0,
		GuardThreshold: -300,
		GuardLow:       300,
		GuardHigh:      4500,
		GuardKnee:      0,
	}
	samples, ver, err := core.SynthesizeIR(flat, centers, p, 500, 50)
	if err != nil {
		fmt.Printf("synth tilt target: FAIL %v\n", err)
		return 1
	}
	measDB, _, _, _ := core.MeasureBands(samples, core.SampleRate)
	errs := make([]float64, core.BandCount)
	meanErr := 0.0
	for i, c := range centers {
		target := 6 * math.Log2(c/1000)
		errs[i] = measDB[i] - target
		meanErr += errs[i]
	}
	meanErr /= float64(core.BandCount)
	maxErr := 0.0
	maxBand := 0
	for i, e := range errs {
		ae := math.Abs(e - meanErr)
		if ae > maxErr {
			maxErr = ae
			maxBand = i
		}
	}
	fmt.Printf("tilt 6dB/oct re-measure max_band_err=%.4f dB at %.1f Hz (limit 0.5) %s\n", maxErr, centers[maxBand], passFail(maxErr < 0.5))
	if maxErr >= 0.5 {
		failed = true
	}
	peakOK := ver.PeakSample >= 0 && ver.PeakSample < 4
	fmt.Printf("min-phase peak sample=%d (limit <4) %s\n", ver.PeakSample, passFail(peakOK))
	if !peakOK {
		failed = true
	}
	tailOK := ver.EnergyAfter50ms < 1e-6
	fmt.Printf("min-phase energy after 50ms=%.3e (limit 1e-6) %s\n", ver.EnergyAfter50ms, passFail(tailOK))
	if !tailOK {
		failed = true
	}
	baseTone := core.DefaultTone()
	baseSamples, _, baseErr := core.SynthesizeIR(flat, centers, baseTone, 500, 50)
	if baseErr != nil {
		fmt.Printf("mic base synth: FAIL %v\n", baseErr)
		return 1
	}
	edgeTone := core.DefaultTone()
	edgeTone.MicPosition = 1.0
	edgeSamples, _, edgeErr := core.SynthesizeIR(flat, centers, edgeTone, 500, 50)
	if edgeErr != nil {
		fmt.Printf("mic edge synth: FAIL %v\n", edgeErr)
		return 1
	}
	edgeRef := octaveBandDB(edgeSamples, core.SampleRate, 125)
	baseRef := octaveBandDB(baseSamples, core.SampleRate, 125)
	edge5k := octaveBandDB(edgeSamples, core.SampleRate, 5000) - edgeRef
	base5k := octaveBandDB(baseSamples, core.SampleRate, 5000) - baseRef
	diff5k := edge5k - base5k
	posHighOK := diff5k <= -6
	fmt.Printf("mic position=1 5kHz octave band rel 125Hz delta=%.2f dB (limit <=-6) %s\n", diff5k, passFail(posHighOK))
	if !posHighOK {
		failed = true
	}
	edge500 := octaveBandDB(edgeSamples, core.SampleRate, 500) - edgeRef
	base500 := octaveBandDB(baseSamples, core.SampleRate, 500) - baseRef
	diff500 := edge500 - base500
	posLowOK := math.Abs(diff500) <= 2
	fmt.Printf("mic position=1 500Hz octave band rel 125Hz delta=%.2f dB (limit +/-2) %s\n", diff500, passFail(posLowOK))
	if !posLowOK {
		failed = true
	}
	distTone := core.DefaultTone()
	distTone.MicDistance = 1.0
	distSamples, _, distErr := core.SynthesizeIR(flat, centers, distTone, 500, 50)
	if distErr != nil {
		fmt.Printf("mic distance synth: FAIL %v\n", distErr)
		return 1
	}
	tailCount := int(0.04 * float64(core.SampleRate))
	if tailCount > len(distSamples) {
		tailCount = len(distSamples)
	}
	tailSum := 0.0
	for i := len(distSamples) - tailCount; i < len(distSamples); i++ {
		tailSum += distSamples[i] * distSamples[i]
	}
	tailRMS := math.Sqrt(tailSum / float64(tailCount))
	distTailOK := tailRMS > 0
	fmt.Printf("mic distance=1 last 40ms rms=%.3e (limit >0) %s\n", tailRMS, passFail(distTailOK))
	if !distTailOK {
		failed = true
	}
	peakOf := func(buf []float64) float64 {
		m := 0.0
		for _, v := range buf {
			if a := math.Abs(v); a > m {
				m = a
			}
		}
		return m
	}
	basePeak := peakOf(baseSamples)
	distPeak := peakOf(distSamples)
	distPeakOK := math.Abs(distPeak-basePeak) < 1e-12
	fmt.Printf("mic distance=1 peak=%.9f base=%.9f (unchanged) %s\n", distPeak, basePeak, passFail(distPeakOK))
	if !distPeakOK {
		failed = true
	}
	pNorm := core.NormalizeTone(baseTone)
	half := core.SynthFFT / 2
	binHz := float64(core.SampleRate) / float64(core.SynthFFT)
	legacyLog := make([]float64, half+1)
	for k := 0; k <= half; k++ {
		f := float64(k) * binHz
		legacyLog[k] = core.DBToLn(core.InterpCurveDB(flat, centers, f) + core.ToneDB(f, pNorm))
	}
	if half >= 1 {
		legacyLog[0] = legacyLog[1] - core.DBToLn(6)
	}
	legacyFull := core.MinPhaseImpulse(legacyLog, core.SynthFFT)
	legacyLen := int(math.Round(500.0 / 1000 * core.SampleRate))
	legacy := make([]float64, legacyLen)
	copy(legacy, legacyFull[:legacyLen])
	legacyFade := int(math.Round(50.0 / 1000 * core.SampleRate))
	for i := 0; i < legacyFade; i++ {
		idx := legacyLen - legacyFade + i
		w := 0.5 * (1 + math.Cos(math.Pi*float64(i)/float64(legacyFade-1)))
		legacy[idx] *= w
	}
	lp := 0.0
	for _, v := range legacy {
		if a := math.Abs(v); a > lp {
			lp = a
		}
	}
	lg := math.Pow(10, core.PeakTargetDB/20) / lp
	for i := range legacy {
		legacy[i] *= lg
	}
	defaultOK := len(legacy) == len(baseSamples)
	if defaultOK {
		for i := range legacy {
			if legacy[i] != baseSamples[i] {
				defaultOK = false
				break
			}
		}
	}
	fmt.Printf("mic defaults 0/0 byte-identical to pre-feature IR %s\n", passFail(defaultOK))
	if !defaultOK {
		failed = true
	}
	cleanData, cleanErr := core.DemoAssetFS.ReadFile(core.DemoCleanAsset)
	var cleanSamples []float64
	cleanRate := 0
	if cleanErr == nil {
		cleanSamples, cleanRate, cleanErr = core.ParseWAVMono(cleanData)
	}
	if cleanErr != nil {
		fmt.Printf("demo riff decode FAIL clean=%v\n", cleanErr)
		failed = true
	} else {
		demoSamples := map[string][]float64{
			"clean":     cleanSamples,
			"overdrive": core.DeriveOverdrive(cleanSamples),
			"dist":      core.DeriveDistortion(cleanSamples),
		}
		demoRates := map[string]int{
			"clean":     cleanRate,
			"overdrive": cleanRate,
			"dist":      cleanRate,
		}
		for _, variant := range core.DemoVariants {
			demo := demoSamples[variant.Name]
			demoRate := demoRates[variant.Name]
			demoDur := core.DemoDuration(len(demo))
			demoLenOK := demoRate == core.SampleRate && len(demo) >= core.SampleRate*4 && len(demo) <= core.SampleRate*8
			demoZeroOK := len(demo) > 0 && math.Abs(demo[0]) < 1e-3 && math.Abs(demo[len(demo)-1]) < 1e-3
			demoPeak := 0.0
			demoFinite := true
			for _, v := range demo {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					demoFinite = false
					continue
				}
				if math.Abs(v) > demoPeak {
					demoPeak = math.Abs(v)
				}
			}
			demoPeakOK := math.Abs(demoPeak-0.7) <= 0.1
			demoRms := 0.0
			if len(demo) > 0 {
				sum := 0.0
				for _, s := range demo {
					if !math.IsNaN(s) && !math.IsInf(s, 0) {
						sum += s * s
					}
				}
				demoRms = math.Sqrt(sum / float64(len(demo)))
			}
			demoCrest := 0.0
			if demoRms > 0 {
				demoCrest = 20 * math.Log10(demoPeak/demoRms)
			}
			fmt.Printf("demo riff %s length=%.3fs samples=%d rate=%d (4-8s) %s\n", variant.Name, demoDur, len(demo), demoRate, passFail(demoLenOK))
			fmt.Printf("demo riff %s loop boundary endpoints %s\n", variant.Name, passFail(demoZeroOK))
			fmt.Printf("demo riff %s peak=%.4f (0.7+/-0.1) %s\n", variant.Name, demoPeak, passFail(demoPeakOK))
			fmt.Printf("demo riff %s rms=%.4f crest=%.2f dB\n", variant.Name, demoRms, demoCrest)
			fmt.Printf("demo riff %s samples finite %s\n", variant.Name, passFail(demoFinite))
			if !demoLenOK || !demoZeroOK || !demoPeakOK || !demoFinite {
				failed = true
			}
		}
	}
	if failed {
		fmt.Println("SELFTEST FAILED")
		return 1
	}
	fmt.Println("SELFTEST OK")
	return 0
}

func octaveBandDB(samples []float64, rate int, center float64) float64 {
	plan := core.NewFFT(core.SynthFFT)
	mag := core.RealFFTMag(plan, samples)
	binHz := float64(rate) / float64(core.SynthFFT)
	lo := center / math.Sqrt2
	hi := center * math.Sqrt2
	sum := 0.0
	count := 0
	for k := 1; k < len(mag); k++ {
		f := float64(k) * binHz
		if f >= lo && f < hi {
			sum += mag[k] * mag[k]
			count++
		}
	}
	if count == 0 {
		return -300
	}
	return core.PowerToDB(sum / float64(count))
}

func passFail(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func runCompare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "ffmpeg executable")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	files := fs.Args()
	if len(files) == 0 {
		fmt.Println("usage: song2ir compare [--ffmpeg path] a.wav b.wav ...")
		return 2
	}
	ffmpegPath := *ffmpeg
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprint(w, "file\tpeak_dBFS\trms_dBFS")
	for _, n := range core.TableNames {
		fmt.Fprintf(w, "\t%s", n)
	}
	fmt.Fprintln(w)
	for _, path := range files {
		samples, rate, err := core.LoadAudioMono(path, ffmpegPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "compare %s: %v\n", path, err)
			return 1
		}
		bands, centers, peakDB, rmsDB := core.MeasureBands(samples, rate)
		table := core.BandTableRel(bands, centers)
		fmt.Fprintf(w, "%s\t%.2f\t%.2f", filepath.Base(path), peakDB, rmsDB)
		for _, v := range table {
			fmt.Fprintf(w, "\t%.2f", v)
		}
		fmt.Fprintln(w)
	}
	w.Flush()
	return 0
}
