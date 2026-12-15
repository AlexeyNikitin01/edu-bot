package ports

import (
	"bot/internal/adapters/telegram"
	"bot/internal/middleware"
	"context"
	"log"

	"gopkg.in/telebot.v3"
)

func StartBot(ctx context.Context, bot *telebot.Bot, identify telebot.MiddlewareFunc, catalog telegram.Catalog, review telegram.Review, practice telegram.Tasks) {
	ConfigureBot(ctx, bot, identify, catalog, review, practice)
	log.Println("Bot is now running. Press CTRL+C to exit")
	go bot.Start()
}

func ConfigureBot(ctx context.Context, bot *telebot.Bot, identify telebot.MiddlewareFunc, catalog telegram.Catalog, review telegram.Review, practice telegram.Tasks) {
	bot.Use(middleware.ContextMiddleware(ctx))
	bot.Use(identify)

	routers(bot, catalog, review, practice)

}
