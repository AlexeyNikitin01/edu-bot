package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bot/internal/adapters/mcp"
	"bot/internal/adapters/postgres"
	"bot/internal/adapters/telemetry"
	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/question"
	"bot/migrations"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)

	stop()

	if err != nil && !errors.Is(err, context.Canceled) {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.LoadMCP()
	if err != nil {
		return err
	}

	id, err := mcp.BindAccount(cfg.Credentials, cfg.TokenDigest)
	if err != nil {
		return err
	}

	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	db, err := postgres.ConnectDSN(startup, cfg.PostgresDSN)
	if err != nil {
		return errors.New("не удалось подключить MCP к PostgreSQL")
	}

	defer db.Close()

	signals, err := telemetry.Start(startup, os.Getenv("TELEMETRY_METRICS_ADDR"), os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"), func(error) {
		log.Print("ошибка сервера метрик MCP")
	})
	if err != nil {
		return errors.New("не удалось запустить наблюдаемость MCP")
	}

	defer func() {
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()

		if err := signals.Close(shutdown); err != nil {
			log.Print("не удалось завершить наблюдаемость MCP")
		}
	}()

	session, err := mcp.OpenSession(startup, id, catalog.NewMCPAccess(postgres.NewLearners(db, signals.For(telemetry.PostgresLearner))))
	if errors.Is(err, catalog.ErrMCPUnauthorized) {
		return err
	}

	if err != nil {
		return errors.New("не удалось проверить учётную запись в PostgreSQL")
	}

	if err := migrations.CheckMCPSchema(startup, db); err != nil {
		return errors.New("не удалось проверить схему MCP в PostgreSQL. Примените миграции проекта и проверьте доступ")
	}

	cancel()

	server := mcp.NewServer(session).WithTelemetry(signals.Recorder)
	cards := signals.WrapCRUD(postgres.NewQuestionCRUD(db), telemetry.CRUDQuestion)
	questions := catalog.NewMCPCardService(cards, question.Card)

	if err := mcp.RegisterQuestionTools(server, questions); err != nil {
		return err
	}

	if err := mcp.RegisterTaskTools(server, catalog.NewMCPCardService(cards, question.Task)); err != nil {
		return err
	}

	if err := mcp.RegisterTagTools(server, questions); err != nil {
		return err
	}

	if err := server.Run(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return errors.New("не удалось завершить сеанс MCP")
	}

	return nil
}
