package ipc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"testing"
	"time"
)

func TestWriteReadMessageRoundTrip(t *testing.T) {
	input := HookInput{
		Hook:     HookBeforeRequest,
		PluginID: "001-auth",
		Ctx: map[string]any{
			"request": map[string]any{"path": "/api/users"},
		},
	}

	payload, err := EncodeHookInput(input)
	if err != nil {
		t.Fatalf("EncodeHookInput() error = %v", err)
	}

	var buffer bytes.Buffer
	if err := WriteMessage(&buffer, payload); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}

	decodedPayload, err := ReadMessage(&buffer)
	if err != nil {
		t.Fatalf("ReadMessage() error = %v", err)
	}

	var decodedInput HookInput
	if err := json.Unmarshal(decodedPayload, &decodedInput); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	if decodedInput.Hook != input.Hook {
		t.Errorf("Hook = %q, want %q", decodedInput.Hook, input.Hook)
	}
	if decodedInput.PluginID != input.PluginID {
		t.Errorf("PluginID = %q, want %q", decodedInput.PluginID, input.PluginID)
	}
}

func TestDecodeHookOutput(t *testing.T) {
	payload := []byte(`{
		"action": "reject",
		"ctxPatch": {"state": {"blocked": true}},
		"reject": {"status": 403, "message": "denied"}
	}`)

	output, err := DecodeHookOutput(payload)
	if err != nil {
		t.Fatalf("DecodeHookOutput() error = %v", err)
	}

	if output.Action != ActionReject {
		t.Errorf("Action = %q, want reject", output.Action)
	}
	if output.Reject == nil || output.Reject.Status != 403 {
		t.Errorf("Reject = %#v, want status 403", output.Reject)
	}
}

func TestClientRoundTripWithStubRuntime(t *testing.T) {
	socketPath := fmt.Sprintf("/tmp/conduit-ipc-%d.sock", time.Now().UnixNano())
	stop := startStubRuntime(t, socketPath)
	defer stop()

	client, err := Dial(socketPath)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer client.Close()

	output, err := client.RoundTrip(t.Context(), HookInput{
		Hook:     HookBeforeRequest,
		PluginID: "001-auth",
		Ctx:      map[string]any{},
	})
	if err != nil {
		t.Fatalf("RoundTrip() error = %v", err)
	}

	if output.Action != ActionContinue {
		t.Errorf("Action = %q, want continue", output.Action)
	}
}

func TestPoolAcquireRelease(t *testing.T) {
	socketPath := fmt.Sprintf("/tmp/conduit-pool-%d.sock", time.Now().UnixNano())
	stop := startStubRuntime(t, socketPath)
	defer stop()

	pool, err := NewPool(socketPath, 2)
	if err != nil {
		t.Fatalf("NewPool() error = %v", err)
	}
	defer pool.Close()

	client, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}

	pool.Release(client)

	reused, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire() second error = %v", err)
	}
	pool.Release(reused)
}

func startStubRuntime(t *testing.T, socketPath string) func() {
	t.Helper()

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}

	stop := make(chan struct{})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				select {
				case <-stop:
					return
				default:
					return
				}
			}
			go handleStubConnection(conn)
		}
	}()

	return func() {
		close(stop)
		_ = listener.Close()
		_ = os.Remove(socketPath)
	}
}

func handleStubConnection(conn net.Conn) {
	defer conn.Close()

	for {
		payload, err := ReadMessage(conn)
		if err != nil {
			return
		}

		var input HookInput
		if err := json.Unmarshal(payload, &input); err != nil {
			return
		}

		output := HookOutput{
			Action:   ActionContinue,
			CtxPatch: map[string]any{},
		}
		response, err := json.Marshal(output)
		if err != nil {
			return
		}
		if err := WriteMessage(conn, response); err != nil {
			return
		}
	}
}
