package main

import (
	"bot/internal/adapters/postgres"
	draftredis "bot/internal/adapters/redis"
	"bot/internal/adapters/scheduler"
	"bot/internal/adapters/telegram"
	"bot/internal/adapters/telemetry"
	"bot/internal/application/catalog"
	"bot/internal/application/enrollment"
	"bot/internal/application/study"
	"bot/internal/config"
	"context"
	"database/sql"
	"github.com/golang-migrate/migrate/v4"
	postgresMigrate "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/pkg/errors"
	"github.com/redis/go-redis/v9"
	"gopkg.in/telebot.v3"
	"log"
	"math/rand"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/golang-migrate/migrate/v4/source/file"

	"bot/internal/ports"
)

func main() {
	log.Println("Starting bot...")
	ctx := context.Background()

	// инициализация подключений к сторонним модулям
	cfg := config.GetConfig()
	db := ConnectDB(ctx, cfg.PSQL)
	defer db.Close()
	redisClient := ConnectRedis(ctx, cfg.CACHE)
	defer redisClient.Close()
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
	enroll := enrollment.New(postgres.NewLearners(db, signals.For(telemetry.PostgresLearner)))

	// инициализация сервисов
	// запуск транспортного слоя
	create := catalog.NewCreation(
		draftredis.NewDrafts(redisClient, cfg.CACHE.GetTTL(), signals.For(telemetry.RedisDraft)),
		postgres.NewQuestionWriter(db, signals.For(telemetry.PostgresQuestion)),
		time.Now,
	)
	catalogAdapter := telegram.NewCatalog(create, nil, signals.For(telemetry.CreateQuestion), signals.For(telemetry.ImportQuestions))
	catalogStore := postgres.NewCatalogStore(db, signals.For(telemetry.PostgresCatalog))
	catalogAdapter.WithManagement(catalog.NewManagement(catalogStore, catalogStore, create), signals.For(telemetry.ManageCatalog))
	reviewStore := postgres.NewReviewStore(db, signals.For(telemetry.ReviewPostgres))
	reservations := draftredis.NewReservations(redisClient, cfg.CACHE.GetTTL(), signals.For(telemetry.ReviewRedis))
	review := study.NewReview(reviewStore, reservations, time.Now, rand.Intn)
	dispatch := study.NewDispatch(reviewStore, reservations, telegram.NewDelivery(bot, signals.For(telemetry.SendQuestion)), time.Now)
	practice := study.NewPractice(postgres.NewPracticeStore(db, signals.For(telemetry.PracticePostgres)), review)
	ports.StartBot(ctx, bot, telegram.Identity(ctx, enroll, signals.For(telemetry.Identify)), catalogAdapter, telegram.NewReview(review, signals.For(telemetry.ReviewQuestion)), telegram.NewTasks(practice, signals.For(telemetry.PracticeTask)))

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

func ConnectDB(ctx context.Context, cfg *config.PG) *sql.DB {
	db, err := postgres.Connect(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}

	// авто-миграции
	driver, err := postgresMigrate.WithInstance(db, &postgresMigrate.Config{
		MigrationsTable: "schema_migrations",
	})
	if err != nil {
		log.Fatal(err)
	}

	m, err := migrate.NewWithDatabaseInstance(
		"file://migrations/postgres",
		"postgres",
		driver,
	)
	if err != nil {
		log.Fatal(err)
	}

	if err = m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		log.Fatal(err)
	}

	log.Println("Migrations applied successfully")
	return db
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

func ConnectRedis(ctx context.Context, cfg *config.Redis) *redis.Client {
	r, err := draftredis.Connect(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	return r
}
