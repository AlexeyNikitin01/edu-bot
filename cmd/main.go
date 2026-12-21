package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	draftredis "bot/internal/adapters/redis"
	"bot/internal/adapters/scheduler"
	"bot/internal/adapters/speech"
	"bot/internal/adapters/sqlite"
	"bot/internal/adapters/telegram"
	"bot/internal/adapters/telemetry"
	"bot/internal/application/catalog"
	"bot/internal/application/enrollment"
	"bot/internal/application/study"
	"bot/internal/config"
	"bot/internal/ports"

	"gopkg.in/telebot.v4"
)

func main() {
	reminders := flag.Bool("study-reminders", false, "send due study reminders and exit")
	checkStorage := flag.Bool("check-storage", false, "check the SQLite configuration and exit")
	flag.Parse()

	cfg, err := config.NewCfg()
	if err != nil {
		log.Fatalf("Не удалось прочитать конфигурацию: %v", err)
	}

	if *checkStorage {
		if !databaseFileExists(cfg.SQLite.Path) {
			log.Fatalf("Файл SQLite отсутствует или пуст: %q. Подготовьте данные до замены бинарника", cfg.SQLite.Path)
		}

		db := ConnectDB(context.Background(), cfg)
		if err := db.Close(); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *reminders {
		if err := runStudyReminders(cfg); err != nil {
			log.Fatal(err)
		}

		return
	}

	log.Println("Starting bot...")

	ctx := context.Background()

	mcpEndpoint, err := config.MCPPublicURL()
	if err != nil {
		log.Fatal(err)
	}

	db := ConnectDB(ctx, cfg)
	defer db.Close()

	bot := ConnectBot(cfg.Token)

	signals, err := telemetry.Start(ctx, cfg.Telemetry.MetricsAddr, cfg.Telemetry.TracesURL, func(err error) {
		log.Printf("Сервер метрик остановлен: %v", err)
	})
	if err != nil {
		log.Fatal("Не удалось запустить наблюдаемость: ", err)
	}

	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := signals.Close(shutdown); err != nil {
			log.Printf("Не удалось завершить отправку телеметрии: %v", err)
		}
	}()

	var drafts ports.Drafts = sqlite.NewDrafts(db, config.DefaultCacheTTL)
	var reservations ports.Reservations = sqlite.NewReservations(db, config.DefaultCacheTTL)
	if cfg.CACHE != nil {
		redisClient, err := draftredis.Connect(ctx, cfg.CACHE)
		if err != nil {
			log.Fatalf("Не удалось подключиться к Redis: %v", err)
		}
		defer redisClient.Close()

		ttl := cfg.CACHE.GetTTL()
		drafts = draftredis.NewCRUDDrafts(signals.WrapCRUD(draftredis.NewDraftRepository(redisClient, ttl), telemetry.CRUDDraft))
		reservations = draftredis.NewReservations(redisClient, ttl, signals.For(telemetry.ReviewRedis))
	}

	enroll := enrollment.New(sqlite.NewLearners(db, signals.For(telemetry.PostgresLearner)))

	// инициализация сервисов
	// запуск транспортного слоя
	create := catalog.NewCreation(
		drafts,
		sqlite.NewQuestionWriter(db, signals.For(telemetry.PostgresQuestion)),
		time.Now,
	)
	catalogAdapter := telegram.NewCatalog(create, nil, signals.For(telemetry.CreateQuestion))
	catalogStore := sqlite.NewCatalogStore(db, signals.For(telemetry.PostgresCatalog))
	tags := signals.WrapCRUD(sqlite.NewTagCRUD(db), telemetry.CRUDTag)
	management := catalog.NewManagement(catalogStore, catalogStore, create).WithTagUpdater(tags).WithTagAudio(signals.WrapTagAudio(catalogStore))
	catalogAdapter.WithManagement(management, signals.For(telemetry.ManageCatalog))
	reviewStore := sqlite.NewReviewStore(db, signals.For(telemetry.ReviewPostgres))
	review := study.NewReview(reviewStore, reservations, time.Now, rand.Intn)
	audio := study.NewCardAudio(signals.WrapSpeech(speech.NewPiper(config.LoadSpeech())))
	audioObserver := signals.For(telemetry.SendCardAudio)
	delivery := telegram.NewDelivery(bot, signals.For(telemetry.SendQuestion)).WithCardAudio(audio, audioObserver)
	dispatch := study.NewDispatch(reviewStore, reservations, delivery, time.Now)
	reviewAdapter := telegram.NewReview(review, dispatch, signals.For(telemetry.ReviewQuestion)).WithCardAudio(audio, audioObserver)
	practice := study.NewPractice(sqlite.NewPracticeStore(db, signals.For(telemetry.PracticePostgres)), review)
	telegram.ConfigureBot(ctx, bot, telegram.Identity(ctx, enroll, signals.For(telemetry.Identify)), catalogAdapter, reviewAdapter, telegram.NewTasks(practice, signals.For(telemetry.PracticeTask)), telegram.MCPOAuthLogin(sqlite.NewMCPOAuth(db)))
	telegram.ConfigureReminders(bot, sqlite.NewStudyReminders(db))

	if mcpEndpoint != nil {
		telegram.ConfigureMCPAccess(bot, mcpEndpoint.String(), catalog.NewMCPTokens(sqlite.NewMCPTokens(db)))
	}

	telegram.StartBot(bot)

	// gracefully shutdown
	workerContext, cancel := context.WithCancel(ctx)
	done := scheduler.Start(workerContext, 2*time.Second, func(ctx context.Context) error {
		return signals.Observe(ctx, telemetry.DispatchQuestions, dispatch.Run)
	}, func(error) {
		log.Println("Не удалось завершить отправку учебных карточек")
	})
	waitForShutdown(bot, cancel, done)
}

func waitForShutdown(bot *telebot.Bot, cancel context.CancelFunc, done <-chan struct{}) {
	stop, unregister := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT)
	defer unregister()

	<-stop.Done()
	cancel()
	bot.Stop()
	<-done

	log.Println("Приложение завершено")
}

func ConnectDB(ctx context.Context, cfg *config.Config) *sql.DB {
	if cfg.PSQL != nil && !databaseFileExists(cfg.SQLite.Path) {
		log.Fatalf("SQLite недоступна для конфигурации с PostgreSQL. Сначала перенесите данные в %q", cfg.SQLite.Path)
	}

	db, err := sqlite.Open(ctx, cfg.SQLite.Path)
	if err != nil {
		log.Fatalf("Не удалось открыть SQLite: %v", err)
	}

	log.Println("Migrations applied successfully")

	return db
}

func databaseFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func ConnectBot(token string) *telebot.Bot {
	pref := telebot.Settings{
		Token:  token,
		Poller: &telebot.LongPoller{Timeout: 10 * time.Second},
		Client: &http.Client{Timeout: 15 * time.Second},
		OnError: func(error, telebot.Context) {
			log.Println("Не удалось обработать событие Telegram")
		},
	}

	b, err := telebot.NewBot(pref)
	if err != nil {
		log.Fatal("Не удалось создать клиент Telegram")
	}

	return b
}
