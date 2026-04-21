package main

import (
	"fmt"
	"os"

	"github.com/gin-gonic/gin"
)

// Główna funkcja programu w Go
func main() {
	// silnik Gin
	r := gin.Default()

	//  Pierwszy endpoint testowy
	r.GET("/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"status":  "ok",
			"message": "Serwer w Go z Gin ",
		})
	})

	//  Drugi prosty endpoint
	r.GET("/hello", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"message": "Cześć! ",
		})
	})

	// Pobieramy numer portu z zmiennej środowiskowej
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080" // domyślny port
	}

	fmt.Printf("🚀 Serwer uruchomiony na http://localhost:%s\n", port)
	fmt.Println("Dostępne endpointy:")
	fmt.Println("   → GET http://localhost:" + port + "/ping")
	fmt.Println("   → GET http://localhost:" + port + "/hello")

	// Uruchamiamy serwer
	r.Run(":" + port)
}
