package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bot/internal/config"
	"bot/internal/ports"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-m":
			os.Exit(fakePiper())
		case "-hide_banner":
			os.Exit(fakeEncoder())
		}
	}

	os.Exit(m.Run())
}

func fakePiper() int {
	input, err := io.ReadAll(os.Stdin)
	speed := slices.Index(os.Args, "--length-scale")

	if err != nil || string(input) != os.Getenv("TEST_SPEECH_TEXT")+"\n" ||
		filepath.Base(os.Args[2]) != os.Getenv("TEST_SPEECH_MODEL") ||
		speed < 0 || speed+1 >= len(os.Args) || os.Args[speed+1] != "1.25" ||
		!slices.Contains(os.Args, "--output-raw") || os.Getenv("PYTHONIOENCODING") != "utf-8" {
		return 1
	}

	switch os.Getenv("TEST_SPEECH_FAILURE") {
	case "piper":
		_, _ = os.Stderr.Write(input)
		return 1
	case "timeout":
		time.Sleep(30 * time.Second)
	}

	_, _ = os.Stdout.Write([]byte{1, 2, 3, 4})

	return 0
}

func fakeEncoder() int {
	input, err := io.ReadAll(os.Stdin)
	if err != nil || !bytes.Equal(input, []byte{1, 2, 3, 4}) || !slices.Contains(os.Args, "libopus") {
		return 1
	}

	rate := slices.Index(os.Args, "-ar")
	if rate < 0 || os.Args[rate+1] != os.Getenv("TEST_SPEECH_RATE") {
		return 1
	}

	switch os.Getenv("TEST_SPEECH_FAILURE") {
	case "encoder":
		return 1
	case "empty":
		return 0
	case "damage":
		_, _ = os.Stdout.WriteString("OggS corrupted")
	case "oversize":
		_, _ = os.Stdout.Write(make([]byte, 5*1024*1024+1))
	default:
		_, _ = os.Stdout.Write(fixtureOpus())
	}

	return 0
}

func fixtureOpus() []byte {
	page := func(flags byte, sequence uint32, samples uint64, packet []byte) []byte {
		header := make([]byte, 28)
		copy(header, "OggS")
		header[5] = flags
		binary.LittleEndian.PutUint64(header[6:], samples)
		binary.LittleEndian.PutUint32(header[14:], 1)
		binary.LittleEndian.PutUint32(header[18:], sequence)
		header[26], header[27] = 1, byte(len(packet))

		return append(header, packet...)
	}

	head := append([]byte("OpusHead"), 1, 1, 0x38, 0x01, 0, 0, 0, 0, 0, 0, 0)
	tags := append([]byte("OpusTags"), make([]byte, 8)...)

	return bytes.Join([][]byte{page(2, 0, 0, head), page(0, 1, 0, tags), page(4, 2, 960, []byte{0xf8, 0xff, 0xfe})}, nil)
}

func testPiperConfig(t *testing.T) config.Speech {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	cfg := config.Speech{PiperBin: executable, FFmpegBin: executable, RussianModel: filepath.Join(dir, "ru.onnx"), EnglishModel: filepath.Join(dir, "en.onnx")}
	for path, rate := range map[string]string{cfg.RussianModel: "22050", cfg.EnglishModel: "24000"} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path+".json", []byte(`{"audio":{"sample_rate":`+rate+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}

	return cfg
}

func TestPiperModels(t *testing.T) {
	piper := NewPiper(testPiperConfig(t))
	for _, tt := range []struct {
		name, text, model, rate string
	}{
		{"вопрос по-русски", "Как называется столица России?", "ru.onnx", "22050"},
		{"ответ по-английски", "The capital of Russia is Moscow.", "en.onnx", "24000"},
		{"русское слово", "Привет", "ru.onnx", "22050"},
		{"английское слово", "book", "en.onnx", "24000"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TEST_SPEECH_TEXT", tt.text)
			t.Setenv("TEST_SPEECH_MODEL", tt.model)
			t.Setenv("TEST_SPEECH_RATE", tt.rate)

			got, err := piper.Synthesize(t.Context(), tt.text)
			if err != nil || !bytes.Equal(got, fixtureOpus()) {
				t.Fatalf("запись %d байт, ошибка %v", len(got), err)
			}
		})
	}
}

func TestPiperUnavailable(t *testing.T) {
	const phrase = "The capital of Russia is Moscow."
	for _, tt := range []struct {
		name         string
		mode         string
		text         string
		missingModel bool
	}{
		{"нет модели", "", phrase, true},
		{"неподдерживаемый язык", "", "Ceci est une phrase en français.", false},
		{"неоднозначный текст", "", "123", false},
		{"сбой Piper", "piper", phrase, false},
		{"сбой FFmpeg", "encoder", phrase, false},
		{"пустой результат", "empty", phrase, false},
		{"повреждённый результат", "damage", phrase, false},
		{"превышение лимита", "oversize", phrase, false},
		{"прерывание по времени", "timeout", phrase, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testPiperConfig(t)
			if tt.missingModel {
				cfg.EnglishModel = ""
			}

			t.Setenv("TEST_SPEECH_TEXT", tt.text)
			t.Setenv("TEST_SPEECH_MODEL", "en.onnx")
			t.Setenv("TEST_SPEECH_RATE", "24000")
			t.Setenv("TEST_SPEECH_FAILURE", tt.mode)

			ctx := t.Context()
			if tt.mode == "timeout" {
				short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
				defer cancel()

				ctx = short
			}

			got, err := NewPiper(cfg).Synthesize(ctx, tt.text)
			if len(got) != 0 || !errors.Is(err, ports.ErrAudioUnavailable) || strings.Contains(err.Error(), tt.text) {
				t.Fatalf("запись %d байт, ошибка %v", len(got), err)
			}

			if tt.mode == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("причина прерывания: %v", err)
			}
		})
	}
}
