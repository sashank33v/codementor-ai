package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/sashank33v/codementor-ai/backend/internal/auth"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	executionclient "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"github.com/sashank33v/codementor-ai/backend/internal/config"
	"github.com/sashank33v/codementor-ai/backend/internal/database"
	"github.com/sashank33v/codementor-ai/backend/internal/execution"
	"github.com/sashank33v/codementor-ai/backend/internal/githubintegration"
	"github.com/sashank33v/codementor-ai/backend/internal/mentor"
	"github.com/sashank33v/codementor-ai/backend/internal/progress"
	"github.com/sashank33v/codementor-ai/backend/internal/question"
	"github.com/sashank33v/codementor-ai/backend/internal/review"
	"github.com/sashank33v/codementor-ai/backend/internal/routes"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("Application failed: %v", err)
	}
}

func run() error {

	// 1. Load application configuration.
	cfg, err := config.Load()

	if err != nil {
		return fmt.Errorf("configuration error: %w", err)
	}

	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return errors.New("DATABASE_URL is required")
	}

	// 2. Handle operating system termination signals.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)

	defer stop()

	// 3. Initialize PostgreSQL connection pool.
	pool, err := database.Connect(
		ctx,
		cfg.DatabaseURL,
	)

	if err != nil {
		return errors.New(
			"database startup failed: check DATABASE_URL and PostgreSQL availability",
		)
	}

	defer func() {
		pool.Close()
		log.Println("PostgreSQL connection pool closed")
	}()

	log.Println("PostgreSQL connection pool initialized successfully")

	// 4. Initialize reusable AI HTTP client.
	aiClient, err := ai.New(cfg.AIServiceURL)

	if err != nil {
		return fmt.Errorf(
			"AI client initialization failed: %w",
			err,
		)
	}

	defer func() {
		aiClient.Close()
		log.Println("AI service HTTP client closed")
	}()

	log.Println("Python AI service HTTP client initialized successfully")

	// 5. Configure Gin environment.
	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	// 6. Initialize router and middleware.
	router := gin.New()

	if err := router.SetTrustedProxies(nil); err != nil {
		return fmt.Errorf(
			"trusted proxy configuration failed: %w",
			err,
		)
	}

	cloudObs, obsErr := startCloudTelemetry(ctx)
	if obsErr != nil {
		log.Println("cloud telemetry unavailable; application continuing")
	}
	if cloudObs != nil {
		defer cloudObs.close()
		log.Println("cloud telemetry enabled")
	}
	var f13 *f13Metrics
	if os.Getenv("F13_METRICS_ENABLED") == "true" {
		f13 = newF13Metrics()
		router.Use(f13.middleware)
	} else if cloudObs == nil {
		router.Use(gin.Logger())
	}
	if cloudObs != nil {
		router.Use(cloudObs.middleware)
	}
	router.Use(gin.Recovery())
	if f13 != nil {
		router.GET("/metrics", f13.serve)
	}
	router.Use(auth.AuthRateLimit())

	// 7. Inject actual dependency readiness checks.
	routes.Register(
		router,
		pool.Ping,
		aiClient.ReadyPing,
	)

	// Register authentication endpoints.
	tokenManager, err := auth.NewTokenManager(
		os.Getenv("JWT_SECRET"),
	)

	if err != nil {
		return fmt.Errorf("authentication configuration failed: %w", err)
	}

	auth.RegisterRoutes(router, pool)

	if err := auth.RegisterLoginRoutes(router, pool, tokenManager); err != nil {
		return fmt.Errorf("authentication initialization failed: %w", err)
	}

	// Register protected authentication endpoints.
	auth.RegisterProtectedRoutes(router, pool, tokenManager)
	auth.RegisterUserRoutes(router, pool, tokenManager)
	auth.RegisterSessionRoutes(router, pool, tokenManager)

	// Execution is deliberately opt-in for trusted local development.
	var runner execution.Runner
	if os.Getenv("EXECUTION_DEV_ENABLED") == "true" {
		client, err := executionclient.New(os.Getenv("EXECUTION_GATEWAY_URL"), os.Getenv("EXECUTION_GATEWAY_TOKEN"), os.Getenv("EXECUTION_CA_B64"))
		if err != nil {
			return fmt.Errorf("execution gateway configuration failed: %w", err)
		}
		defer client.Close()
		runner = client
	}
	var cloudExecutor *executionclient.OnlineCompiler
	executionAPI := execution.NewAPI(pool, runner)
	if os.Getenv("ONLINECOMPILER_ENABLED") == "true" {
		if runner != nil {
			return errors.New("select only one execution mode")
		}
		cloud, err := executionclient.NewOnlineCompiler(os.Getenv("ONLINECOMPILER_API_KEY"))
		if err != nil {
			return errors.New("cloud execution configuration failed")
		}
		defer cloud.Close()
		cloudExecutor = cloud
		executionAPI.EnableCloudPlayground(cloud)
		log.Println("OnlineCompiler consent-based playground enabled; trusted grading disabled")
	}
	var cloudPractice *execution.CloudPracticeRunner
	if os.Getenv("ONLINECOMPILER_PRACTICE_ENABLED") == "true" {
		if cloudExecutor == nil {
			return errors.New("cloud practice requires cloud execution mode")
		}
		cloudPractice = execution.NewCloudPracticeRunner(cloudExecutor)
		executionAPI.EnableCloudPractice(cloudPractice)
		log.Println("OnlineCompiler guided learning enabled; private and strict grading remain disabled")
	}
	executionAPI.RegisterRoutes(router, tokenManager)

	// LLM status is protected; generation remains server-to-server.
	var llmClient *ai.LLMClient
	if secret := os.Getenv("LLM_INTERNAL_TOKEN"); secret != "" {
		llmClient, err = ai.NewLLM(cfg.AIServiceURL, secret)
		if err != nil {
			return fmt.Errorf("LLM client configuration failed: %w", err)
		}
		defer llmClient.Close()
	}
	router.GET("/api/v1/llm/status", auth.RequireAuth(pool, tokenManager), func(c *gin.Context) {
		if llmClient == nil {
			c.JSON(http.StatusOK, gin.H{"status": "disabled", "providers": []string{}})
			return
		}
		status, err := llmClient.Status(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "LLM service unavailable"})
			return
		}
		c.JSON(http.StatusOK, status)
	})

	// RAG status is authenticated; retrieval and generation remain internal.
	router.GET("/api/v1/rag/status", auth.RequireAuth(pool, tokenManager), func(c *gin.Context) {
		if llmClient == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RAG service unavailable"})
			return
		}
		status, err := llmClient.RAGStatus(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RAG service unavailable"})
			return
		}
		c.JSON(http.StatusOK, status)
	})

	// F6: review verification uses either the trusted runner or separately consented cloud execution.
	reviewAPI := review.NewAPI(pool, llmClient, runner)
	if os.Getenv("ONLINECOMPILER_REVIEW_ENABLED") == "true" {
		if cloudExecutor == nil {
			return errors.New("cloud review verification requires cloud execution mode")
		}
		reviewAPI.EnableCloudVerification(cloudExecutor)
	}
	reviewAPI.RegisterRoutes(router, tokenManager)

	// F7: generated questions are published only after oracle and execution validation.
	questionAPI := question.NewAPI(pool, llmClient, runner)
	if cloudPractice != nil {
		questionAPI.EnableCloudPractice(cloudPractice)
	}
	questionAPI.RegisterRoutes(router, tokenManager)
	mentor.NewAPI(pool, llmClient).RegisterRoutes(router, tokenManager)
	progress.NewAPI(pool).RegisterRoutes(router, tokenManager)
	githubAPI, err := githubintegration.NewAPI(pool, os.Getenv("GITHUB_TOKEN_KEY"))
	if err != nil {
		return errors.New("GitHub token encryption configuration invalid")
	}
	githubAPI.RegisterRoutes(router, tokenManager)

	// 8. Configure HTTP server.
	addr, err := f13ListenAddress(os.Getenv("HTTP_BIND_HOST"), cfg.Port)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	// 9. Create TCP listener.
	listener, err := net.Listen(
		"tcp",
		server.Addr,
	)

	if err != nil {
		return fmt.Errorf(
			"failed to create HTTP listener: %w",
			err,
		)
	}

	defer listener.Close()

	log.Printf(
		"CodeMentor AI backend starting on port %s [%s]",
		cfg.Port,
		cfg.Environment,
	)

	// 10. Start server with graceful shutdown support.
	return serveHTTP(ctx, server, listener)
}
