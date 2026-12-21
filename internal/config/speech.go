package config

import "os"

type Speech struct {
	PiperURL     string
	PiperBin     string
	FFmpegBin    string
	RussianModel string
	EnglishModel string
}

func LoadSpeech() Speech {
	return Speech{
		PiperURL:     os.Getenv("PIPER_URL"),
		PiperBin:     os.Getenv("PIPER_BIN"),
		FFmpegBin:    os.Getenv("FFMPEG_BIN"),
		RussianModel: os.Getenv("PIPER_MODEL_RU"),
		EnglishModel: os.Getenv("PIPER_MODEL_EN"),
	}
}
