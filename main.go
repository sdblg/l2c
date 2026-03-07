package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/sdblg/l2c/internal/converter"
)

const defaultPort = "8080"
const defaultDataDir = "./data"

func main() {
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = defaultDataDir
	}

	engine, err := converter.NewEngine(dataDir)
	if err != nil {
		log.Fatalf("failed to create converter engine: %v", err)
	}

	app := fiber.New(fiber.Config{
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	})

	app.Use(logger.New())
	app.Use(recover.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins: "*",
		AllowHeaders: "Origin, Content-Type, Accept",
		AllowMethods: "GET, POST, OPTIONS",
	}))

	app.Get("/health", healthHandler)
	app.Post("/v1/convert", convertHandler(engine))

	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	// Graceful shutdown via channel
	shutdownCh := make(chan os.Signal, 1)
	signal.Notify(shutdownCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := app.Listen(":" + port); err != nil {
			log.Fatalf("server listen: %v", err)
		}
	}()

	<-shutdownCh
	log.Println("shutting down gracefully...")

	if err := app.Shutdown(); err != nil {
		log.Printf("shutdown error: %v", err)
	}

	log.Println("server stopped")
}

func healthHandler(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ok"})
}

type convertRequest struct {
	Text string `json:"text"`
}

type convertResponse struct {
	Text string `json:"text"`
}

func convertHandler(engine *converter.Engine) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req convertRequest
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "invalid JSON: " + err.Error(),
			})
		}
		out := engine.Convert(req.Text)
		return c.JSON(convertResponse{Text: out})
	}
}
