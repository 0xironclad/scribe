package main

import (
	"context"
	"log"

	"github.com/0xironclad/scribe/db"
)

func main() {
	pool, err := db.ConnectFromEnv(context.Background())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	log.Print("Connected to the database successfully")
}
