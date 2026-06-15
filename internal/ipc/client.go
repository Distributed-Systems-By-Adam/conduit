package ipc

import (
	"context"
	"fmt"
	"net"
	"sync"
)

// Client sends framed hook messages over a single UDS connection.
type Client struct {
	conn net.Conn
	mu   sync.Mutex
}

// Dial connects to the Deno runtime socket.
func Dial(socketPath string) (*Client, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("dial unix %q: %w", socketPath, err)
	}

	return &Client{conn: conn}, nil
}

// RoundTrip sends hook input and waits for hook output on this connection.
func (client *Client) RoundTrip(ctx context.Context, input HookInput) (*HookOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	client.mu.Lock()
	defer client.mu.Unlock()

	if err := client.setReadDeadline(ctx); err != nil {
		return nil, err
	}

	payload, err := EncodeHookInput(input)
	if err != nil {
		return nil, err
	}
	if err := WriteMessage(client.conn, payload); err != nil {
		return nil, fmt.Errorf("write hook input: %w", err)
	}

	response, err := ReadMessage(client.conn)
	if err != nil {
		return nil, fmt.Errorf("read hook output: %w", err)
	}

	return DecodeHookOutput(response)
}

// Close shuts down the underlying connection.
func (client *Client) Close() error {
	return client.conn.Close()
}

func (client *Client) setReadDeadline(ctx context.Context) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil
	}
	return client.conn.SetReadDeadline(deadline)
}
