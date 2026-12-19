package telegram

import (
	"context"
	"log"

	"gopkg.in/telebot.v4"
)

func StartBot(ctx context.Context, bot *telebot.Bot, identify telebot.MiddlewareFunc, catalog Catalog, review Review, practice Tasks) {
	ConfigureBot(ctx, bot, identify, catalog, review, practice)
	log.Println("Bot is now running. Press CTRL+C to exit")

	go bot.Start()
}

func ConfigureBot(ctx context.Context, bot *telebot.Bot, identify telebot.MiddlewareFunc, catalog Catalog, review Review, practice Tasks) {
	bot.Use(contextMiddleware(ctx))
	bot.Use(identify)

	routers(bot, catalog, review, practice)
}
