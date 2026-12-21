package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"bot/internal/config"
	"bot/internal/ports"

	"github.com/pemistahl/lingua-go"
)

const (
	synthesisTimeout = 12 * time.Second
	maxVoiceBytes    = 5 * 1024 * 1024
)

var (
	errPiper       = errors.New("сбой локального синтеза Piper")
	errVoiceEncode = errors.New("сбой кодирования голосовой записи")
	errVoiceData   = errors.New("некорректная голосовая запись OGG/Opus")
	errVoiceSize   = errors.New("превышен допустимый размер голосовой записи")
)

type piperModel struct {
	path       string
	sampleRate int
}

type Piper struct {
	piper, ffmpeg    string
	russian, english piperModel
	detector         lingua.LanguageDetector
	service          *piperService
}

func NewPiper(cfg config.Speech) Piper {
	p := Piper{
		detector: lingua.NewLanguageDetectorBuilder().FromLanguages(
			lingua.Russian, lingua.English, lingua.Belarusian, lingua.Ukrainian,
			lingua.Bulgarian, lingua.French, lingua.German, lingua.Spanish,
			lingua.Portuguese, lingua.Italian,
		).WithMinimumRelativeDistance(0.10).Build(),
	}
	if cfg.PiperURL != "" {
		p.service = newPiperService(cfg.PiperURL)
		return p
	}

	p.piper, _ = exec.LookPath(cfg.PiperBin)
	p.ffmpeg, _ = exec.LookPath(cfg.FFmpegBin)
	p.russian, p.english = loadModel(cfg.RussianModel), loadModel(cfg.EnglishModel)

	return p
}

func loadModel(path string) piperModel {
	if filepath.Ext(path) != ".onnx" {
		return piperModel{}
	}

	absolute, err := filepath.Abs(path)
	if err != nil {
		return piperModel{}
	}

	if file, err := os.Stat(absolute); err != nil || !file.Mode().IsRegular() {
		return piperModel{}
	}

	settings, err := os.Open(absolute + ".json")
	if err != nil {
		return piperModel{}
	}
	defer settings.Close()

	var model struct {
		Audio struct {
			SampleRate int `json:"sample_rate"`
		} `json:"audio"`
	}
	if err = json.NewDecoder(io.LimitReader(settings, 1<<20)).Decode(&model); err != nil || model.Audio.SampleRate <= 0 {
		return piperModel{}
	}

	return piperModel{path: absolute, sampleRate: model.Audio.SampleRate}
}

func (p Piper) Synthesize(ctx context.Context, text string) ([]byte, error) {
	run, cancel := context.WithTimeout(ctx, synthesisTimeout)
	defer cancel()

	if err := run.Err(); err != nil {
		return nil, errors.Join(ports.ErrAudioUnavailable, err)
	}

	if p.service == nil && (p.piper == "" || p.ffmpeg == "" || (p.russian.path == "" && p.english.path == "")) {
		return nil, errors.Join(ports.ErrAudioUnavailable, ports.ErrAudioConfiguration)
	}

	language, err := p.language(text)
	if err != nil {
		return nil, errors.Join(ports.ErrAudioUnavailable, err, run.Err())
	}

	var voice []byte
	if p.service != nil {
		voice, err = p.service.synthesize(run, text, language)
	} else {
		model := p.english
		if language == "ru" {
			model = p.russian
		}

		if model.path == "" {
			return nil, errors.Join(ports.ErrAudioUnavailable, ports.ErrAudioConfiguration)
		}

		voice, err = p.encode(run, text, model)
	}

	if err != nil {
		return nil, errors.Join(ports.ErrAudioUnavailable, err)
	}

	return voice, nil
}

func (p Piper) language(text string) (string, error) {
	for _, letter := range text {
		if unicode.IsLetter(letter) && !unicode.In(letter, unicode.Cyrillic, unicode.Latin) {
			return "", ports.ErrAudioLanguage
		}
	}

	lang, ok := p.detector.DetectLanguageOf(text)
	if !ok {
		return "", ports.ErrAudioLanguage
	}

	switch lang {
	case lingua.Russian:
		return "ru", nil
	case lingua.English:
		return "en", nil
	default:
		return "", ports.ErrAudioLanguage
	}
}

func (p Piper) encode(ctx context.Context, text string, model piperModel) ([]byte, error) {
	run, stop := context.WithCancel(ctx)
	defer stop()

	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, errVoiceEncode
	}
	defer reader.Close()
	defer writer.Close()

	synth := exec.CommandContext(run, p.piper, "-m", model.path, "-c", model.path+".json", "--length-scale", "1.25", "--output-raw")

	synth.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
	synth.Stdin = strings.NewReader(text + "\n")
	synth.Stdout = writer

	encoder := exec.CommandContext(run, p.ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "s16le", "-ar", strconv.Itoa(model.sampleRate), "-ac", "1", "-i", "pipe:0",
		"-c:a", "libopus", "-f", "ogg", "pipe:1")
	encoder.Stdin = reader
	buf := voiceBuffer{stop: stop}
	encoder.Stdout = &buf

	if err := encoder.Start(); err != nil {
		return nil, errors.Join(errVoiceEncode, ctx.Err())
	}

	_ = reader.Close()

	if err := synth.Start(); err != nil {
		stop()

		_ = encoder.Wait()

		return nil, errors.Join(errPiper, ctx.Err())
	}

	_ = writer.Close()

	result := make(chan error, 2)
	go waitProcess(synth, errPiper, result)
	go waitProcess(encoder, errVoiceEncode, result)

	first := <-result
	if first != nil {
		stop()
	}

	second := <-result
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case buf.overflow:
		return nil, errVoiceSize
	case first != nil || second != nil:
		return nil, errors.Join(first, second)
	case !oggOpus(buf.data.Bytes()):
		return nil, errVoiceData
	default:
		return buf.data.Bytes(), nil
	}
}

func waitProcess(command *exec.Cmd, operation error, result chan<- error) {
	if command.Wait() == nil {
		result <- nil
		return
	}

	result <- operation
}

type voiceBuffer struct {
	data     bytes.Buffer
	stop     context.CancelFunc
	overflow bool
}

func (w *voiceBuffer) Write(data []byte) (int, error) {
	if len(data) > maxVoiceBytes-w.data.Len() {
		w.overflow = true
		w.stop()

		return 0, errVoiceSize
	}

	return w.data.Write(data)
}

func oggOpus(data []byte) bool {
	var (
		serial, sequence uint32
		preSkip          uint16
	)

	for len(data) >= 27 {
		if string(data[:4]) != "OggS" || data[4] != 0 || binary.LittleEndian.Uint32(data[18:]) != sequence {
			return false
		}

		header := 27 + int(data[26])
		if len(data) < header {
			return false
		}

		end := header
		for _, size := range data[27:header] {
			end += int(size)
		}

		if len(data) < end {
			return false
		}

		pageSerial := binary.LittleEndian.Uint32(data[14:])

		packet := data[header:end]
		if sequence == 0 {
			if data[5]&2 == 0 || len(packet) < 19 || string(packet[:8]) != "OpusHead" || packet[9] != 1 {
				return false
			}

			serial, preSkip = pageSerial, binary.LittleEndian.Uint16(packet[10:])
		} else if pageSerial != serial || (sequence == 1 && !bytes.HasPrefix(packet, []byte("OpusTags"))) {
			return false
		}

		if data[5]&4 != 0 {
			return sequence >= 2 && end == len(data) && len(packet) > 0 &&
				binary.LittleEndian.Uint64(data[6:]) > uint64(preSkip)
		}

		sequence++
		data = data[end:]
	}

	return false
}
