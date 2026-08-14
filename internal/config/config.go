package config

import "os"

type Config struct {
	Addr               string
	DatabaseURL        string
	RedisURL           string
	EthereumRPCURL     string
	EthereumPrivateKey string
}

func Load() Config {
	addr := os.Getenv("BLOCKPAY_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	return Config{
		Addr:               addr,
		DatabaseURL:        os.Getenv("BLOCKPAY_DATABASE_URL"),
		RedisURL:           os.Getenv("BLOCKPAY_REDIS_URL"),
		EthereumRPCURL:     os.Getenv("BLOCKPAY_ETHEREUM_RPC_URL"),
		EthereumPrivateKey: os.Getenv("BLOCKPAY_ETHEREUM_PRIVATE_KEY"),
	}
}
