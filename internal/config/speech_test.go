package config

import "testing"

func TestLoadSpeech(t *testing.T) {
	const (
		piper   = "/opt/speech tools/piper"
		ffmpeg  = "/opt/speech tools/ffmpeg"
		russian = "/opt/voices/ru.onnx"
		english = "/opt/voices/en.onnx"
	)

	tests := []struct {
		name string
		want Speech
	}{
		{name: "disabled"},
		{
			name: "both models",
			want: Speech{PiperBin: piper, FFmpegBin: ffmpeg, RussianModel: russian, EnglishModel: english},
		},
		{
			name: "Russian model only",
			want: Speech{PiperBin: piper, FFmpegBin: ffmpeg, RussianModel: russian},
		},
		{
			name: "English model only",
			want: Speech{PiperBin: piper, FFmpegBin: ffmpeg, EnglishModel: english},
		},
		{
			name: "executables missing",
			want: Speech{RussianModel: russian, EnglishModel: english},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PIPER_BIN", tt.want.PiperBin)
			t.Setenv("FFMPEG_BIN", tt.want.FFmpegBin)
			t.Setenv("PIPER_MODEL_RU", tt.want.RussianModel)
			t.Setenv("PIPER_MODEL_EN", tt.want.EnglishModel)

			if got := LoadSpeech(); got != tt.want {
				t.Errorf("LoadSpeech() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
