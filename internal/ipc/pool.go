package ipc

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

const defaultPoolSize = 8

// Pool leases UDS connections for in-flight HTTP requests.
type Pool struct {
	socketPath string
	size       int

	mu     sync.Mutex
	closed bool
	idle   chan *Client
}

// NewPool creates a connection pool for the runtime socket.
func NewPool(socketPath string, size int) (*Pool, error) {
	if socketPath == "" {
		return nil, errors.New("socketPath is required")
	}
	if size <= 0 {
		size = defaultPoolSize
	}

	return &Pool{
		socketPath: socketPath,
		size:       size,
		idle:       make(chan *Client, size),
	}, nil
}

// Acquire returns a pooled connection or dials a new one when idle is empty.
func (pool *Pool) Acquire(ctx context.Context) (*Client, error) {
	pool.mu.Lock()
	if pool.closed {
		pool.mu.Unlock()
		return nil, errors.New("ipc pool is closed")
	}
	idle := pool.idle
	pool.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case client := <-idle:
		return client, nil
	default:
		return pool.dial(ctx)
	}
}

// Release returns a connection to the pool or closes it when full.
func (pool *Pool) Release(client *Client) {
	if client == nil || client.IsBroken() {
		if client != nil {
			_ = client.Close()
		}
		return
	}

	pool.mu.Lock()
	if pool.closed {
		pool.mu.Unlock()
		_ = client.Close()
		return
	}
	idle := pool.idle
	pool.mu.Unlock()

	select {
	case idle <- client:
	default:
		_ = client.Close()
	}
}

// Close drains and closes all pooled connections.
func (pool *Pool) Close() error {
	pool.mu.Lock()
	defer pool.mu.Unlock()

	pool.closed = true
	close(pool.idle)
	for client := range pool.idle {
		_ = client.Close()
	}

	return nil
}

func (pool *Pool) dial(ctx context.Context) (*Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client, err := Dial(pool.socketPath)
	if err != nil {
		return nil, fmt.Errorf("dial runtime socket: %w", err)
	}
	return client, nil
}
