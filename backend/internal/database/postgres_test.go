package database

import (
	"context"
	"testing"
)

func TestConnectEmptyURL(t *testing.T) {
	pool, err := Connect(
		context.Background(),
		"",
	)

	if pool != nil {
		pool.Close()
		t.Fatal("expected nil pool")
	}

	if err == nil {
		t.Fatal("expected database URL error")
	}
}

func TestConnectWhitespaceURL(t *testing.T) {
	pool, err := Connect(
		context.Background(),
		"   ",
	)

	if pool != nil {
		pool.Close()
		t.Fatal("expected nil pool")
	}

	if err == nil {
		t.Fatal("expected database URL error")
	}
}

func TestConnectInvalidURL(t *testing.T) {
	pool, err := Connect(
		context.Background(),
		"postgres://%",
	)

	if pool != nil {
		pool.Close()
		t.Fatal("expected nil pool")
	}

	if err == nil {
		t.Fatal("expected invalid URL error")
	}
}
