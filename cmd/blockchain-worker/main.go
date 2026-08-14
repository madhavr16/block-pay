package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"os/signal"
	"syscall"

	"block-pay/internal/blockchain"
	"block-pay/internal/cache"
	"block-pay/internal/config"
	"block-pay/internal/store"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	if cfg.DatabaseURL == "" {
		log.Fatal("BLOCKPAY_DATABASE_URL is required for blockchain worker")
	}

	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	repo := store.NewPostgres(db)
	if cfg.EthereumRPCURL == "" || cfg.EthereumPrivateKey == "" {
		log.Fatal("BLOCKPAY_ETHEREUM_RPC_URL and BLOCKPAY_ETHEREUM_PRIVATE_KEY are required for blockchain worker")
	}

	client, err := blockchain.DialEthereum(ctx, cfg.EthereumRPCURL, cfg.EthereumPrivateKey)
	if err != nil {
		log.Fatalf("connect to Ethereum: %v", err)
	}
	defer client.Close()

	worker := blockchain.NewWorker(repo, client)
	if cfg.RedisURL != "" {
		opts, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			log.Fatalf("parse Redis URL: %v", err)
		}
		redisClient := redis.NewClient(opts)
		defer redisClient.Close()
		if err := redisClient.Ping(ctx).Err(); err != nil {
			log.Fatalf("connect to Redis: %v", err)
		}
		worker.WithPaymentCache(cache.NewRedis(redisClient))
	}

	log.Println("block-pay blockchain worker started")
	if err := worker.Run(ctx); err != nil {
		log.Fatalf("blockchain worker failed: %v", err)
	}
}
