package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"stock-market-demo/internal/handler"
	"stock-market-demo/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func main() {
	// Port priority: --port flag > PORT env var > 8080 default.
	portFlag := flag.String("port", "", "port to listen on (overrides PORT env)")
	flag.Parse()

	port := *portFlag
	if port == "" {
		port = os.Getenv("PORT")
	}
	if port == "" {
		port = "8080"
	}

	db, err := openDB()
	if err != nil {
		log.Fatalf("connect db: %v", err)
	}

	repo, err := repository.NewRepository(db)
	if err != nil {
		log.Fatalf("init repository: %v", err)
	}

	h := handler.NewHandler(repo)

	r := gin.Default()
	r.POST("/wallets/:wallet_id/stocks/:stock_name", h.BuySell)
	r.GET("/wallets/:wallet_id", h.GetWallet)
	r.GET("/wallets/:wallet_id/stocks/:stock_name", h.GetWalletStock)
	r.GET("/stocks", h.GetBank)
	r.POST("/stocks", h.SetBank)
	r.GET("/log", h.GetLog)
	r.POST("/chaos", h.Chaos)

	// Used by nginx to check whether this instance is alive before routing
	// traffic to it. Returns 200 OK with a plain "ok" body.
	r.GET("/healthz", func(c *gin.Context) { c.String(200, "ok") })

	fmt.Printf("🚀 Stock Market Simulator listening on :%s\n", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("server: %v", err)
	}
}

// openDB opens a database connection based on environment variables.
//
// DB_DRIVER=postgres uses Postgres via DB_DSN — required in the HA Docker
// setup where multiple app instances share one database.
//
// Any other value (or unset) falls back to SQLite, which needs no external
// service and is used for local development and unit tests.
func openDB() (*gorm.DB, error) {
	if os.Getenv("DB_DRIVER") == "postgres" {
		dsn := os.Getenv("DB_DSN")
		if dsn == "" {
			return nil, fmt.Errorf("DB_DRIVER=postgres requires DB_DSN env var")
		}
		log.Printf("using postgres database")
		return gorm.Open(postgres.Open(dsn), &gorm.Config{})
	}

	path := os.Getenv("DB_PATH")
	if path == "" {
		path = "stock.db"
	}
	log.Printf("using sqlite database: %s", path)
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	// WAL (Write-Ahead Log) allows concurrent readers during a write,
	// improving throughput when multiple goroutines hit the database.
	// busy_timeout makes SQLite wait up to 5s for a lock instead of
	// immediately returning SQLITE_BUSY. Not needed under Postgres.
	db.Exec("PRAGMA journal_mode=WAL;")
	db.Exec("PRAGMA synchronous=NORMAL;")
	db.Exec("PRAGMA busy_timeout=5000;")
	return db, nil
}
