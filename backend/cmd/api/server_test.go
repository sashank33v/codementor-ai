package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestGracefulShutdownCompletesActiveRequest(t *testing.T) {

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")

	if err != nil {
		t.Fatal(err)
	}

	defer listener.Close()

	requestStarted := make(chan struct{})
	releaseRequest := make(chan struct{})
	shutdownStarted := make(chan struct{})

	var releaseOnce sync.Once

	release := func() {
		releaseOnce.Do(func() {
			close(releaseRequest)
		})
	}

	defer release()

	server := &http.Server{
		Handler: http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {

				close(requestStarted)

				select {
				case <-releaseRequest:
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("completed"))

				case <-r.Context().Done():
				}
			},
		),
	}

	defer server.Close()

	server.RegisterOnShutdown(func() {
		close(shutdownStarted)
	})

	serverDone := make(chan error, 1)

	go func() {
		serverDone <- serveHTTP(ctx, server, listener)
	}()

	requestDone := make(chan error, 1)

	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	defer client.CloseIdleConnections()

	go func() {

		response, err := client.Get(
			"http://" + listener.Addr().String(),
		)

		if err != nil {
			requestDone <- err
			return
		}

		defer response.Body.Close()

		body, err := io.ReadAll(response.Body)

		if err == nil &&
			(response.StatusCode != http.StatusOK ||
				string(body) != "completed") {

			err = fmt.Errorf("unexpected HTTP response")
		}

		requestDone <- err
	}()

	// Ensure request is already being processed.
	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}

	// Simulate application termination.
	cancel()

	// Confirm graceful shutdown has started.
	select {
	case <-shutdownStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not start")
	}

	// Allow active request to complete.
	release()

	select {
	case err := <-requestDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("active request did not complete")
	}

	// Verify HTTP server terminated successfully.
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}

	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}
