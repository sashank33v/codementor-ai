package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

const shutdownTimeout = 10 * time.Second

func serveHTTP(
	ctx context.Context,
	server *http.Server,
	listener net.Listener,
) error {

	serverErrors := make(chan error, 1)

	// Start accepting HTTP requests.
	go func() {
		serverErrors <- server.Serve(listener)
	}()

	select {

	// Handle unexpected server termination.
	case err := <-serverErrors:

		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}

		return fmt.Errorf(
			"HTTP server failed: %w",
			err,
		)

	// Handle application shutdown signal.
	case <-ctx.Done():

		log.Println("Shutdown signal received")

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			shutdownTimeout,
		)

		defer cancel()

		// Allow active requests to complete.
		if err := server.Shutdown(shutdownCtx); err != nil {

			// Force-close remaining HTTP connections.
			_ = server.Close()

			<-serverErrors

			return fmt.Errorf(
				"graceful shutdown failed: %w",
				err,
			)
		}

		err := <-serverErrors

		if err != nil &&
			!errors.Is(err, http.ErrServerClosed) {

			return err
		}

		log.Println("HTTP server shutdown completed")

		return nil
	}
}
