package gctx

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

func TestNewSnapshotFromRequest(t *testing.T) {
	request := httptestRequest(t, "POST", "/api/users?role=admin", `{"name":"alice"}`, "application/json")

	snapshot, err := NewSnapshot(request, map[string]any{"env": "test"}, 65536, 16*1024*1024, NewBodyStore())
	if err != nil {
		t.Fatalf("NewSnapshot() error = %v", err)
	}

	if snapshot.Request.Method != "POST" {
		t.Fatalf("method = %q, want POST", snapshot.Request.Method)
	}
	if snapshot.Request.Path != "/api/users" {
		t.Fatalf("path = %q, want /api/users", snapshot.Request.Path)
	}
	if snapshot.Request.Query["role"] != "admin" {
		t.Fatalf("query role = %q, want admin", snapshot.Request.Query["role"])
	}
	if snapshot.Request.Headers["Content-Type"] != "application/json" {
		t.Fatalf("content-type = %q", snapshot.Request.Headers["Content-Type"])
	}

	body, ok := snapshot.Request.Body.(map[string]any)
	if !ok {
		t.Fatalf("body type = %T, want map", snapshot.Request.Body)
	}
	if body["name"] != "alice" {
		t.Fatalf("body name = %v, want alice", body["name"])
	}
	if snapshot.Config["env"] != "test" {
		t.Fatalf("config env = %v, want test", snapshot.Config["env"])
	}
}

func TestNewSnapshotOmitsLargeBinaryBody(t *testing.T) {
	largeBody := bytes.Repeat([]byte("x"), 70000)
	request := httptestRequest(t, "PUT", "/upload", string(largeBody), "application/octet-stream")

	store := NewBodyStore()
	snapshot, err := NewSnapshot(request, nil, 65536, 16*1024*1024, store)
	if err != nil {
		t.Fatalf("NewSnapshot() error = %v", err)
	}

	if snapshot.Request.Body != nil {
		t.Fatalf("body = %v, want omitted for large binary", snapshot.Request.Body)
	}
	if snapshot.Request.BodyRef == "" {
		t.Fatal("bodyRef should be set for large binary body")
	}
	if snapshot.Request.BodySize != int64(len(largeBody)) {
		t.Fatalf("bodySize = %d, want %d", snapshot.Request.BodySize, len(largeBody))
	}

	resolved, found := store.Resolve(snapshot.Request.BodyRef)
	if !found {
		t.Fatalf("bodyRef %q should resolve in the store", snapshot.Request.BodyRef)
	}
	if !bytes.Equal(resolved, largeBody) {
		t.Fatalf("resolved body length = %d, want %d", len(resolved), len(largeBody))
	}
}

func TestSnapshotToMapRoundTrip(t *testing.T) {
	request := httptestRequest(t, "GET", "/health", "", "")
	snapshot, err := NewSnapshot(request, nil, 65536, 16*1024*1024, NewBodyStore())
	if err != nil {
		t.Fatalf("NewSnapshot() error = %v", err)
	}

	asMap := snapshot.ToMap()
	if asMap["request"] == nil {
		t.Fatal("request missing from map")
	}
	if asMap["state"] == nil {
		t.Fatal("state missing from map")
	}
}

func TestNewSnapshotRejectsOversizedBody(t *testing.T) {
	largeBody := bytes.Repeat([]byte("x"), 2048)
	request := httptestRequest(t, "POST", "/api/users", string(largeBody), "text/plain")

	_, err := NewSnapshot(request, nil, 65536, 1024, NewBodyStore())
	if !IsRequestBodyTooLarge(err) {
		t.Fatalf("NewSnapshot() error = %v, want ErrRequestBodyTooLarge", err)
	}
}

func httptestRequest(t *testing.T, method, target, body, contentType string) *http.Request {
	t.Helper()

	request, err := http.NewRequest(method, "http://gateway.local"+target, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	return request
}

func TestSnapshotJSONShape(t *testing.T) {
	request := httptestRequest(t, "GET", "/x", "", "")
	snapshot, err := NewSnapshot(request, nil, 65536, 16*1024*1024, NewBodyStore())
	if err != nil {
		t.Fatalf("NewSnapshot() error = %v", err)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if decoded["request"] == nil || decoded["response"] == nil || decoded["state"] == nil {
		t.Fatalf("decoded = %#v", decoded)
	}
}
