package main

import (
	"log"
	"net/http"
	"os"

	"database/sql"
	"github.com/example/sqlforge/internal/db"
	"github.com/example/sqlforge/internal/handler"
	_ "github.com/lib/pq"
)

func main() {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Println("DATABASE_URL not set; server starts but DB-dependent endpoints will fail")
	}

	var loader *db.Loader
	if dbURL != "" {
		conn, err := sql.Open("postgres", dbURL)
		if err == nil {
			conn.SetMaxOpenConns(5)
			conn.SetMaxIdleConns(2)
			loader = db.NewLoader(conn)
		}
	}

	h := handler.New(dbURL)
	if loader != nil {
		h.SetLoader(loader)
	}

	http.HandleFunc("/health", h.Health)
	http.HandleFunc("/api/metadata", h.Metadata)
	http.HandleFunc("/api/metadata/export", h.ExportMetadata)
	http.HandleFunc("/api/metadata/erd", h.ERD)
	http.HandleFunc("/api/metadata/erd/save", h.SaveERD)
	http.HandleFunc("/api/metadata/save", h.SaveMetadata)
	http.HandleFunc("/erd", h.ERDPage)
	http.HandleFunc("/api/query", h.Query)
	http.HandleFunc("/", h.Explorer)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("starting sqlforge on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
