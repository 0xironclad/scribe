package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/0xironclad/scribe/db"
	"github.com/0xironclad/scribe/internal/store"
)

func main() {
	if err := db.MigrateFromEnv(); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	pool, err := db.ConnectFromEnv(context.Background())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	userID, err := stubUserIDFromEnv()
	if err != nil {
		log.Fatalf("auth: %v", err)
	}

	srv := &Server{notes: store.NewPostgresNoteRepository(pool)}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, srv.routes(stubAuth(userID))))
}
