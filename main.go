package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/sdblg/l2c/internal/converter"
	"golang.org/x/time/rate"
)

const defaultPort = "8080"
const defaultDataDir = "./data"

var (
	ipLimiters   = make(map[string]*rate.Limiter)
	ipLimitersMu sync.Mutex
)

func getLimiter(ip string) *rate.Limiter {
	ipLimitersMu.Lock()
	defer ipLimitersMu.Unlock()
	if lim, ok := ipLimiters[ip]; ok {
		return lim
	}
	lim := rate.NewLimiter(5, 10) // 5 req/s, burst 10
	ipLimiters[ip] = lim
	return lim
}

func rateLimitMiddleware(c *fiber.Ctx) error {
	ip := c.IP()
	lim := getLimiter(ip)
	if !lim.Allow() {
		return c.Status(http.StatusTooManyRequests).JSON(fiber.Map{
			"error": "Too many requests. Please slow down.",
		})
	}
	return c.Next()
}

func main() {
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = defaultDataDir
	}

	engine, err := converter.NewEngine(dataDir)
	if err != nil {
		log.Fatalf("failed to create converter engine: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.StartBackgroundWorker(ctx)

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
	app.Post("/v1/convert", rateLimitMiddleware, convertHandler(engine))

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
	cancel()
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
