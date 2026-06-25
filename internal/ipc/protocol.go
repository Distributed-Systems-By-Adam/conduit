package ipc

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	frameHeaderSize = 4
	maxMessageBytes = 16 * 1024 * 1024
)

// HookName identifies which plugin request hook Go drives over the wire.
//
// onError is intentionally absent: it runs inside the Deno runtime, scoped to
// the plugin whose hook threw, because the thrown Error object is only available
// there and is not serialized across the IPC boundary. Go must not drive it.
type HookName string

const (
	HookBeforeRequest HookName = "beforeRequest"
	HookAfterResponse HookName = "afterResponse"
)

// Action describes how Go should proceed after a hook completes.
type Action string

const (
	ActionContinue Action = "continue"
	ActionReject   Action = "reject"
	ActionModify   Action = "modify"
	ActionForward  Action = "forward"
)

// HookInput is the wire message Go sends for one plugin, one hook.
type HookInput struct {
	Hook     HookName       `json:"hook"`
	PluginID string         `json:"pluginId"`
	Ctx      map[string]any `json:"ctx"`
}

// RejectInfo carries rejection details when action is reject.
type RejectInfo struct {
	Status  int    `json:"status"`
	Message string `json:"message,omitempty"`
}

// ForwardInfo carries an alternate upstream target when action is forward.
type ForwardInfo struct {
	Target string `json:"target"`
}

// WritableSection identifies a ctxPatch section plugins may declare in policy.
type WritableSection string

const (
	SectionRequest  WritableSection = "request"
	SectionResponse WritableSection = "response"
	SectionState    WritableSection = "state"
	SectionUser     WritableSection = "user"
)

// PatchViolationAction is the intended handling for a patch violation.
type PatchViolationAction string

const (
	ViolationActionStrip  PatchViolationAction = "strip"
	ViolationActionReject PatchViolationAction = "reject"
)

// PatchViolationReason classifies why a patch section was stripped or rejected.
type PatchViolationReason string

const (
	ReasonUndeclaredWrite PatchViolationReason = "undeclared_write"
	ReasonInvariantFailed PatchViolationReason = "invariant_failed"
	ReasonSafetyReject    PatchViolationReason = "safety_reject"
)

// PatchViolation is a structured ACL or invariant violation from the runtime.
type PatchViolation struct {
	PluginID string               `json:"pluginId"`
	Section  WritableSection      `json:"section"`
	Action   PatchViolationAction `json:"action"`
	Reason   PatchViolationReason `json:"reason"`
}

// HookOutput is the wire message Deno returns after executing a hook.
type HookOutput struct {
	Action     Action             `json:"action"`
	CtxPatch   map[string]any     `json:"ctxPatch,omitempty"`
	Violations []PatchViolation   `json:"violations,omitempty"`
	Reject     *RejectInfo        `json:"reject,omitempty"`
	Forward    *ForwardInfo       `json:"forward,omitempty"`
}

// WriteMessage frames payload with a 4-byte big-endian length prefix.
func WriteMessage(writer io.Writer, payload []byte) error {
	if len(payload) > maxMessageBytes {
		return fmt.Errorf("message size %d exceeds max %d", len(payload), maxMessageBytes)
	}

	header := make([]byte, frameHeaderSize)
	binary.BigEndian.PutUint32(header, uint32(len(payload)))

	if _, err := writer.Write(header); err != nil {
		return fmt.Errorf("write frame header: %w", err)
	}
	if _, err := writer.Write(payload); err != nil {
		return fmt.Errorf("write frame body: %w", err)
	}

	return nil
}

// ReadMessage reads a length-prefixed JSON frame from reader.
func ReadMessage(reader io.Reader) ([]byte, error) {
	header := make([]byte, frameHeaderSize)
	if _, err := io.ReadFull(reader, header); err != nil {
		return nil, fmt.Errorf("read frame header: %w", err)
	}

	size := binary.BigEndian.Uint32(header)
	if size == 0 {
		return nil, errors.New("empty frame body")
	}
	if size > maxMessageBytes {
		return nil, fmt.Errorf("frame size %d exceeds max %d", size, maxMessageBytes)
	}

	payload := make([]byte, size)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, fmt.Errorf("read frame body: %w", err)
	}

	return payload, nil
}

// EncodeHookInput marshals input to JSON bytes.
func EncodeHookInput(input HookInput) ([]byte, error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshal hook input: %w", err)
	}
	return payload, nil
}

// DecodeHookOutput unmarshals JSON bytes into HookOutput.
func DecodeHookOutput(payload []byte) (*HookOutput, error) {
	output := &HookOutput{}
	if err := json.Unmarshal(payload, output); err != nil {
		return nil, fmt.Errorf("unmarshal hook output: %w", err)
	}
	return output, nil
}
