package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"bot/internal/application/study"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

const (
	questionVoiceLabel = "Озвучивание вопроса · синтетический голос"
	answerVoiceLabel   = "Озвучивание ответа · синтетический голос"
	audioUnavailable   = "Озвучивание недоступно"
)

type cardSpeech struct {
	audio   *study.CardAudio
	observe func(context.Context, func(context.Context) error) error
}

func (s cardSpeech) run(ctx context.Context, call func(context.Context) error) error {
	if s.observe == nil {
		return call(ctx)
	}

	return s.observe(ctx, call)
}

func voiceFromBytes(data []byte) *telebot.Voice {
	if len(data) == 0 {
		return nil
	}

	file := telebot.FromDisk("card.ogg")
	file.FileLocal = ""
	file.FileReader = bytes.NewReader(data)

	return &telebot.Voice{File: file}
}

func questionVoiceFrom(message *telebot.Message) *telebot.Voice {
	if message.RichMessage == nil {
		return nil
	}

	for _, block := range message.RichMessage.Blocks {
		if block.VoiceNote != nil && block.VoiceNote.FileID != "" && block.Caption != nil &&
			block.Caption.Text.Plain == questionVoiceLabel {
			return &telebot.Voice{File: telebot.File{FileID: block.VoiceNote.FileID}}
		}
	}

	return nil
}

func richReview(card ports.Card, show bool, questionVoice, answerVoice *telebot.Voice, unavailable bool) *telebot.InputRichMessage {
	paragraph := func(text string) telebot.InputRichBlockParagraph {
		return telebot.InputRichBlockParagraph{Text: telebot.RichText{Plain: text}}
	}
	heading := func(text string) telebot.InputRichBlockSectionHeading {
		return telebot.InputRichBlockSectionHeading{Text: telebot.RichText{Plain: text}, Size: 4}
	}
	voiceBlock := func(voice *telebot.Voice, label string) telebot.InputRichBlockVoiceNote {
		return telebot.InputRichBlockVoiceNote{
			VoiceNote: voice,
			Caption:   &telebot.RichBlockCaption{Text: telebot.RichText{Plain: label}},
		}
	}
	blocks := []telebot.InputRichBlock{heading("🔁 Вопрос")}
	if card.Tag != "" {
		blocks = append(blocks, paragraph(card.Tag))
	}

	blocks = append(blocks, paragraph(card.Text))
	if questionVoice != nil {
		blocks = append(blocks, voiceBlock(questionVoice, questionVoiceLabel))
	}

	if show {
		blocks = append(blocks, heading("Ответ"), paragraph(card.Answer))
		if answerVoice != nil {
			blocks = append(blocks, voiceBlock(answerVoice, answerVoiceLabel))
		}
	}

	if unavailable {
		blocks = append(blocks, paragraph(audioUnavailable))
	}

	blocks = append(blocks, paragraph(fmt.Sprintf("Показов: %d · Верно: %d · Неверно: %d", card.Shown, card.Correct, card.Wrong)))

	return &telebot.InputRichMessage{Blocks: blocks}
}

func richReviewRejected(err error) bool {
	var apiError *telebot.Error

	return errors.As(err, &apiError) && (apiError.Code == 400 || apiError.Code == 403)
}

func reviewTextWithAudioStatus(card ports.Card, show, unavailable bool) string {
	text := reviewText(card, show)
	if unavailable {
		text += "\n\n<i>" + audioUnavailable + "</i>"
	}

	return text
}
