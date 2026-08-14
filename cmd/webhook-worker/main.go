package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"os/signal"
	"syscall"

	"block-pay/internal/config"
	"block-pay/internal/store"
	"block-pay/internal/webhook"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		log.Fatal("BLOCKPAY_DATABASE_URL is required for webhook worker")
	}

	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	repo := store.NewPostgres(db)
	worker := webhook.NewWorker(repo)

	log.Println("block-pay webhook worker started")
	if err := worker.Run(ctx); err != nil {
		log.Fatalf("webhook worker failed: %v", err)
	}
}
