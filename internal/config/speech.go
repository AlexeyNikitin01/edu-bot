package config

import "os"

type Speech struct {
	PiperBin     string
	FFmpegBin    string
	RussianModel string
	EnglishModel string
}

func LoadSpeech() Speech {
	return Speech{
		PiperBin:     os.Getenv("PIPER_BIN"),
		FFmpegBin:    os.Getenv("FFMPEG_BIN"),
		RussianModel: os.Getenv("PIPER_MODEL_RU"),
		EnglishModel: os.Getenv("PIPER_MODEL_EN"),
	}
}
