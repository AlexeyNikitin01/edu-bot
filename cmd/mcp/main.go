package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"bot/internal/adapters/mcp"
	"bot/internal/adapters/sqlite"
	"bot/internal/adapters/telemetry"
	"bot/internal/application/catalog"
	"bot/internal/config"
	"bot/internal/domain/learner"
	"bot/internal/domain/question"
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
	address := strings.TrimSpace(os.Getenv("MCP_HTTP_ADDR"))

	var (
		path     string
		id       learner.ID
		endpoint *url.URL
		oauthCfg config.MCPOAuth
	)

	if address == "" {
		cfg, err := config.LoadMCP()
		if err != nil {
			return err
		}

		id, err = mcp.BindAccount(cfg.Credentials, cfg.TokenDigest)
		if err != nil {
			return err
		}

		path = cfg.DatabasePath
	} else {
		publicURL, err := config.MCPPublicURL()
		if err != nil {
			return err
		}

		if publicURL == nil {
			return errors.New("укажите публичный HTTPS-адрес MCP_PUBLIC_URL")
		}

		endpoint = publicURL

		oauthCfg, err = config.LoadMCPOAuth()
		if err != nil {
			return err
		}

		path = config.SQLitePath("")
	}

	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := os.Stat(path); err != nil {
		return errors.New("база SQLite бота недоступна. Укажите её путь через SQLITE_PATH")
	}

	db, err := sqlite.Open(startup, path)
	if err != nil {
		return errors.New("не удалось открыть базу SQLite для MCP")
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

	var server *mcp.Server

	if endpoint == nil {
		session, err := mcp.OpenSession(startup, id, catalog.NewMCPAccess(sqlite.NewLearners(db, signals.For(telemetry.PostgresLearner))))
		if errors.Is(err, catalog.ErrMCPUnauthorized) {
			return err
		}

		if err != nil {
			return errors.New("не удалось проверить учётную запись в SQLite")
		}

		server = mcp.NewServer(session)
	} else {
		server = mcp.NewHTTPServer()

		if oauthCfg.ClientID != "" {
			oauth := mcp.NewOAuth(oauthCfg, endpoint, sqlite.NewMCPOAuth(db))

			server.WithOAuth(oauth)
			go oauth.PurgeExpired(ctx)
		}
	}

	cancel()
	server.WithTelemetry(signals.Recorder)

	cards := signals.WrapCRUD(sqlite.NewQuestionCRUD(db), telemetry.CRUDQuestion)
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

	if endpoint != nil {
		return serveHTTP(ctx, address, server.HTTPHandler(catalog.NewMCPTokens(sqlite.NewMCPTokens(db)), endpoint))
	}

	if err := server.Run(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return errors.New("не удалось завершить сеанс MCP")
	}

	return nil
}

func serveHTTP(ctx context.Context, address string, handler http.Handler) error {
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       time.Minute,
	}

	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}

		return ctx.Err()
	}
}
