package core

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
)

func ffmpegResampleFilter() string {
	return "aresample=48000:resampler=soxr:precision=28"
}

func DecodeMono48(input, ffmpegPath string) ([]float64, error) {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-i", input, "-vn", "-af", ffmpegResampleFilter(), "-f", "f32le", "-ac", "1", "-ar", "48000", "pipe:1"}
	cmd := exec.Command(ffmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	raw, readErr := io.ReadAll(stdout)
	waitErr := cmd.Wait()
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		return nil, errors.New("ffmpeg decode failed: " + msg)
	}
	if readErr != nil {
		return nil, readErr
	}
	n := len(raw) / 4
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		bits := binary.LittleEndian.Uint32(raw[i*4 : i*4+4])
		out[i] = float64(math.Float32frombits(bits))
	}
	return out, nil
}

func decodeStereo48(input, ffmpegPath string) ([]float64, []float64, error) {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-i", input, "-vn", "-af", ffmpegResampleFilter(), "-f", "f32le", "-ac", "2", "-ar", "48000", "pipe:1"}
	cmd := exec.Command(ffmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	raw, readErr := io.ReadAll(stdout)
	waitErr := cmd.Wait()
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		return nil, nil, errors.New("ffmpeg decode failed: " + msg)
	}
	if readErr != nil {
		return nil, nil, readErr
	}
	frames := len(raw) / 8
	left := make([]float64, frames)
	right := make([]float64, frames)
	for i := 0; i < frames; i++ {
		off := i * 8
		left[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off : off+4])))
		right[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[off+4 : off+8])))
	}
	return left, right, nil
}

func EncodeWAVFFmpeg(samples []float64, path, ffmpegPath string) error {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-f", "f32le", "-ar", "48000", "-ac", "1", "-i", "pipe:0", "-c:a", "pcm_s24le", "-ar", "48000", "-ac", "1", "-f", "wav", path}
	cmd := exec.Command(ffmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	buf := make([]byte, len(samples)*4)
	for i, s := range samples {
		binary.LittleEndian.PutUint32(buf[i*4:i*4+4], math.Float32bits(float32(s)))
	}
	_, writeErr := stdin.Write(buf)
	closeErr := stdin.Close()
	waitErr := cmd.Wait()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		return errors.New("ffmpeg encode failed: " + msg)
	}
	return nil
}

func WriteWAV24(samples []float64, path string) error {
	dataLen := len(samples) * 3
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+dataLen))
	b.WriteString("WAVE")
	b.WriteString("fmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint32(SampleRate))
	binary.Write(&b, binary.LittleEndian, uint32(SampleRate*3))
	binary.Write(&b, binary.LittleEndian, uint16(3))
	binary.Write(&b, binary.LittleEndian, uint16(24))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(dataLen))
	for _, s := range samples {
		if s > 1 {
			s = 1
		}
		if s < -1 {
			s = -1
		}
		v := int32(math.Round(s * 8388607))
		b.WriteByte(byte(v))
		b.WriteByte(byte(v >> 8))
		b.WriteByte(byte(v >> 16))
	}
	return os.WriteFile(path, b.Bytes(), 0644)
}

func ReadWAVMono(path string) ([]float64, int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	return ParseWAVMono(raw)
}

func ParseWAVMono(raw []byte) ([]float64, int, error) {
	if len(raw) < 12 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a RIFF/WAVE file")
	}
	pos := 12
	format := uint16(0)
	channels := 0
	rate := 0
	bits := 0
	blockAlign := 0
	var data []byte
	for pos+8 <= len(raw) {
		id := string(raw[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		pos += 8
		if size < 0 || pos+size > len(raw) {
			size = len(raw) - pos
		}
		chunk := raw[pos : pos+size]
		if id == "fmt " && len(chunk) >= 16 {
			format = binary.LittleEndian.Uint16(chunk[0:2])
			channels = int(binary.LittleEndian.Uint16(chunk[2:4]))
			rate = int(binary.LittleEndian.Uint32(chunk[4:8]))
			blockAlign = int(binary.LittleEndian.Uint16(chunk[12:14]))
			bits = int(binary.LittleEndian.Uint16(chunk[14:16]))
			if format == 0xFFFE && len(chunk) >= 26 {
				format = binary.LittleEndian.Uint16(chunk[24:26])
			}
		}
		if id == "data" {
			data = chunk
		}
		pos += size
		if size%2 == 1 {
			pos++
		}
	}
	if format == 0 || channels <= 0 || rate <= 0 || bits <= 0 || len(data) == 0 {
		return nil, 0, errors.New("incomplete WAV file")
	}
	bytesPerSample := bits / 8
	if bytesPerSample <= 0 {
		return nil, 0, errors.New("unsupported WAV bit depth")
	}
	frameSize := bytesPerSample * channels
	if frameSize <= 0 {
		return nil, 0, errors.New("invalid WAV frame size")
	}
	if blockAlign > 0 && blockAlign != frameSize {
		frameSize = blockAlign
	}
	frames := len(data) / frameSize
	out := make([]float64, frames)
	for i := 0; i < frames; i++ {
		sum := 0.0
		for c := 0; c < channels; c++ {
			off := i*frameSize + c*bytesPerSample
			if off+bytesPerSample > len(data) {
				break
			}
			s := data[off : off+bytesPerSample]
			var v float64
			switch {
			case format == 3 && bits == 32:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(s)))
			case format == 3 && bits == 64:
				v = math.Float64frombits(binary.LittleEndian.Uint64(s))
			case format == 1 && bits == 8:
				v = (float64(s[0]) - 128) / 128
			case format == 1 && bits == 16:
				v = float64(int16(binary.LittleEndian.Uint16(s))) / 32768
			case format == 1 && bits == 24:
				x := int32(s[0]) | int32(s[1])<<8 | int32(s[2])<<16
				if x&0x800000 != 0 {
					x |= ^0xFFFFFF
				}
				v = float64(x) / 8388608
			case format == 1 && bits == 32:
				v = float64(int32(binary.LittleEndian.Uint32(s))) / 2147483648
			default:
				return nil, 0, fmt.Errorf("unsupported WAV format %d/%d-bit", format, bits)
			}
			sum += v
		}
		out[i] = sum / float64(channels)
	}
	return out, rate, nil
}

func LoadAudioMono(path, ffmpegPath string) ([]float64, int, error) {
	if s, rate, err := ReadWAVMono(path); err == nil && len(s) > 0 {
		if rate == SampleRate {
			return s, rate, nil
		}
		resampled, err := DecodeMono48(path, ffmpegPath)
		if err != nil {
			return nil, 0, err
		}
		return resampled, SampleRate, nil
	}
	s, err := DecodeMono48(path, ffmpegPath)
	if err != nil {
		return nil, 0, err
	}
	return s, SampleRate, nil
}
