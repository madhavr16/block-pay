package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"block-pay/internal/cache"
	"block-pay/internal/config"
	"block-pay/internal/httpapi"
	"block-pay/internal/store"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

type Server struct {
	config config.Config
	store  store.Store
	cache  cache.PaymentCache
	db     *sql.DB
	redis  *redis.Client
}

func NewServer(cfg config.Config) *Server {
	server := &Server{config: cfg}
	if cfg.DatabaseURL == "" {
		server.store = store.NewMemory()
	} else {
		db, err := sql.Open("pgx", cfg.DatabaseURL)
		if err != nil {
			panic(fmt.Errorf("open database: %w", err))
		}

		db.SetMaxOpenConns(10)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(30 * time.Minute)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			panic(fmt.Errorf("ping database: %w", err))
		}

		server.db = db
		server.store = store.NewPostgres(db)
	}

	if cfg.RedisURL == "" {
		server.cache = cache.NewMemory()
		return server
	}

	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		panic(fmt.Errorf("parse redis url: %w", err))
	}

	client := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		panic(fmt.Errorf("ping redis: %w", err))
	}

	server.redis = client
	server.cache = cache.NewRedis(client)
	return server
}

func (s *Server) Handler() http.Handler {
	readyCheck := func(ctx context.Context) error {
		if s.db != nil {
			if err := s.db.PingContext(ctx); err != nil {
				return err
			}
		}
		if s.redis != nil {
			if err := s.redis.Ping(ctx).Err(); err != nil {
				return err
			}
		}
		return nil
	}

	return httpapi.NewRouter(s.store, s.cache, readyCheck)
}
