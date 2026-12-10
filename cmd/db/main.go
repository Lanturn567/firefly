package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/Lanturn567/firefly/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "migrate" && os.Args[1] != "seed") {
		log.Fatal("usage: go run ./cmd/db migrate|seed")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		log.Fatal("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if os.Args[1] == "migrate" {
		err = migrations.Apply(ctx, pool)
	} else {
		err = migrations.Seed(ctx, pool)
	}
	if err != nil {
		log.Fatal(err)
	}
	log.Print(os.Args[1] + " complete")
}
