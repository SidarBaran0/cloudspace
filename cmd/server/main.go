package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"dat515/internal/db"
	"dat515/internal/handler"
	"dat515/internal/storage"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

	pool, err := db.NewPool(ctx)
	if err != nil {
		cancel()
		log.Fatalf("database connection failed: %v", err)
	}
	defer pool.Close()

	if err := db.RunMigrations(ctx, pool); err != nil {
		cancel()
		log.Fatalf("database migration failed: %v", err)
	}
	cancel()

	storageCtx, storageCancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	swiftStore, err := storage.NewSwiftStore(storageCtx)
	storageCancel()
	if err != nil {
		log.Fatalf("object storage connection failed: %v", err)
	}

	http.HandleFunc("/health", handler.Health)
	http.Handle("/", http.FileServer(http.Dir("/app/frontend")))

	authHandler := &handler.AuthHandler{DB: pool}
	keycloakHandler := &handler.KeycloakHandler{DB: pool}
	sessionHandler := &handler.SessionHandler{DB: pool}

	http.HandleFunc("/login", authHandler.Login)
	http.HandleFunc("/session", sessionHandler.Get)
	http.HandleFunc("/login/keycloak", keycloakHandler.Login)
	http.HandleFunc("/account/keycloak/challenge", keycloakHandler.CreateLinkChallenge)
	http.HandleFunc("/account/keycloak/link", keycloakHandler.Link)
	http.HandleFunc("/logout", authHandler.Logout)

	fileHandler := &handler.FileHandler{
		DB:    pool,
		Store: swiftStore,
	}
	http.Handle("/files", fileHandler)
	http.Handle("/files/", fileHandler)
	http.Handle("/shared-files", fileHandler)
	http.Handle("/shared-by-me", fileHandler)

	log.Println("database and object storage connections successful")

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("server listening on :%s", port)

	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}
