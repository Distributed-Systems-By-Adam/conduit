package ipc

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

// Client sends framed hook messages over a single UDS connection.
type Client struct {
	conn    net.Conn
	mu      sync.Mutex
	broken  bool
}

// ContinueOutput is the synthetic hook result used when a hook is skipped.
func ContinueOutput() *HookOutput {
	return &HookOutput{
		Action:   ActionContinue,
		CtxPatch: map[string]any{},
	}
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
	return client.RoundTripWithHardDeadline(ctx, time.Time{}, input)
}

// RoundTripWithHardDeadline sends hook input with an optional absolute socket deadline.
func (client *Client) RoundTripWithHardDeadline(
	ctx context.Context,
	hardDeadline time.Time,
	input HookInput,
) (*HookOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	client.mu.Lock()
	defer client.mu.Unlock()

	if client.broken {
		return nil, fmt.Errorf("ipc connection is broken")
	}

	if err := client.setDeadlines(ctx, hardDeadline); err != nil {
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

// Discard closes the connection and marks it unusable for pooling.
func (client *Client) Discard() error {
	client.mu.Lock()
	defer client.mu.Unlock()

	client.broken = true
	if client.conn == nil {
		return nil
	}
	return client.conn.Close()
}

// IsBroken reports whether the connection was invalidated.
func (client *Client) IsBroken() bool {
	client.mu.Lock()
	defer client.mu.Unlock()
	return client.broken
}

// Close shuts down the underlying connection.
func (client *Client) Close() error {
	return client.Discard()
}

func (client *Client) setDeadlines(ctx context.Context, hardDeadline time.Time) error {
	deadline, hasDeadline := ctx.Deadline()
	effective := hardDeadline

	if hasDeadline && (effective.IsZero() || deadline.Before(effective)) {
		effective = deadline
	}
	if effective.IsZero() {
		return nil
	}

	if err := client.conn.SetDeadline(effective); err != nil {
		return fmt.Errorf("set connection deadline: %w", err)
	}
	return nil
}
