package server

import (
	"database/sql"
	"log"
	"net/http"
	"os"

	"github.com/ninofelino12/sqlbuilder/internal/db"
	"github.com/ninofelino12/sqlbuilder/internal/handler"

	_ "github.com/lib/pq"
)

// Run configures and starts the SQL Forge HTTP server.
func Run() error {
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

	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.Health)
	mux.HandleFunc("/api/metadata", h.Metadata)
	mux.HandleFunc("/api/metadata/export", h.ExportMetadata)
	mux.HandleFunc("/api/metadata/one-to-many", h.OneToMany)
	mux.HandleFunc("/api/one-to-many/data", h.OneToManyData)
	mux.HandleFunc("/api/metadata/erd", h.ERD)
	mux.HandleFunc("/api/metadata/erd/save", h.SaveERD)
	mux.HandleFunc("/api/metadata/save", h.SaveMetadata)
	mux.HandleFunc("/erd", h.ERDPage)
	mux.HandleFunc("/api/query", h.Query)
	mux.HandleFunc("/api/docs", h.APIDocs)
	mux.HandleFunc("/", h.Explorer)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	if os.Getenv("DISCORD_WEBHOOK_URL") == "" {
		log.Println("DISCORD_WEBHOOK_URL not set; page access reports are disabled")
	} else {
		log.Println("page access reports will be sent to Discord")
	}

	log.Printf("starting sqlforge on :%s", port)
	return http.ListenAndServe(":"+port, h.ReportPageViews(mux))
}
