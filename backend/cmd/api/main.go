package main

import (
	"log"

	"github.com/gin-gonic/gin"
)

func main() {
	// Initialize Gin router
	router := gin.New()

	// Register global middleware
	router.Use(gin.Logger())
	router.Use(gin.Recovery())

	// Start HTTP server
	log.Println("CodeMentor AI backend starting on port 8080")

	if err := router.Run(":8080"); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
