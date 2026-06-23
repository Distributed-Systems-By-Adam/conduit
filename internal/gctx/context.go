package gctx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// ErrRequestBodyTooLarge is returned when the inbound body exceeds the configured limit.
var ErrRequestBodyTooLarge = errors.New("request body too large")

// IsRequestBodyTooLarge reports whether err indicates an oversized request body.
func IsRequestBodyTooLarge(err error) bool {
	return errors.Is(err, ErrRequestBodyTooLarge)
}

const (
	defaultBodyThresholdBytes    = 65536
	defaultMaxRequestBodyBytes   = 16 * 1024 * 1024
)

// Snapshot is the serializable gateway context sent to the Deno runtime.
type Snapshot struct {
	Request  RequestSnapshot  `json:"request"`
	Response ResponseSnapshot `json:"response"`
	User     map[string]any   `json:"user,omitempty"`
	State    map[string]any   `json:"state"`
	Config   map[string]any   `json:"config,omitempty"`
	TraceID  string           `json:"traceId,omitempty"`
}

// RequestSnapshot holds inbound request fields plugins may read or patch.
type RequestSnapshot struct {
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Headers     map[string]string `json:"headers"`
	Query       map[string]string `json:"query"`
	Body        any               `json:"body,omitempty"`
	BodyRef     string            `json:"bodyRef,omitempty"`
	BodySize    int64             `json:"bodySize,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
}

// ResponseSnapshot holds outbound response fields plugins may read or patch.
type ResponseSnapshot struct {
	Status      int               `json:"status,omitempty"`
	Headers     map[string]string `json:"headers"`
	Body        any               `json:"body,omitempty"`
	BodyRef     string            `json:"bodyRef,omitempty"`
	BodySize    int64             `json:"bodySize,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
}

// NewSnapshot builds a ctx snapshot from an HTTP request and optional config.
// Large or binary request bodies are offloaded to store and referenced by token
// instead of being inlined; a nil store falls back to an unresolvable token.
func NewSnapshot(
	request *http.Request,
	cfg map[string]any,
	bodyThresholdBytes int,
	maxRequestBodyBytes int,
	store *BodyStore,
) (*Snapshot, error) {
	if bodyThresholdBytes <= 0 {
		bodyThresholdBytes = defaultBodyThresholdBytes
	}
	if maxRequestBodyBytes <= 0 {
		maxRequestBodyBytes = defaultMaxRequestBodyBytes
	}
	if store == nil {
		store = NewBodyStore()
	}

	snapshot := &Snapshot{
		Request: RequestSnapshot{
			Method:  request.Method,
			Path:    request.URL.Path,
			Headers: copyHeaderMap(request.Header),
			Query:   copyQueryMap(request.URL.Query()),
		},
		Response: ResponseSnapshot{
			Headers: map[string]string{},
		},
		State:  map[string]any{},
		Config: copyConfig(cfg),
	}

	if err := attachRequestBody(request, &snapshot.Request, bodyThresholdBytes, maxRequestBodyBytes, store); err != nil {
		return nil, err
	}

	return snapshot, nil
}

// ToMap returns the snapshot as a generic map for IPC encoding.
func (snapshot *Snapshot) ToMap() map[string]any {
	data, err := json.Marshal(snapshot)
	if err != nil {
		return map[string]any{}
	}

	result := map[string]any{}
	if err := json.Unmarshal(data, &result); err != nil {
		return map[string]any{}
	}
	return result
}

func attachRequestBody(
	request *http.Request,
	reqSnapshot *RequestSnapshot,
	threshold int,
	maxRequestBodyBytes int,
	store *BodyStore,
) error {
	bodyBytes, err := readBoundedRequestBody(request, int64(maxRequestBodyBytes))
	if err != nil {
		return err
	}
	if len(bodyBytes) == 0 {
		return nil
	}

	contentType := request.Header.Get("Content-Type")
	if len(bodyBytes) > threshold || !isTextLikeContentType(contentType) {
		reqSnapshot.BodyRef = store.Put(bodyBytes)
		reqSnapshot.BodySize = int64(len(bodyBytes))
		reqSnapshot.ContentType = contentType
		return nil
	}

	if isJSONContentType(contentType) {
		var parsed any
		if err := json.Unmarshal(bodyBytes, &parsed); err == nil {
			reqSnapshot.Body = parsed
			return nil
		}
	}

	reqSnapshot.Body = string(bodyBytes)
	return nil
}

func readBoundedRequestBody(request *http.Request, maxBytes int64) ([]byte, error) {
	if request.Body == nil {
		return nil, nil
	}

	limitedBody := http.MaxBytesReader(nil, request.Body, maxBytes)
	bodyBytes, err := io.ReadAll(limitedBody)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return nil, ErrRequestBodyTooLarge
		}
		return nil, err
	}

	request.Body = io.NopCloser(strings.NewReader(string(bodyBytes)))
	return bodyBytes, nil
}

func copyHeaderMap(headers http.Header) map[string]string {
	result := make(map[string]string, len(headers))
	for key, values := range headers {
		if len(values) == 0 {
			continue
		}
		result[key] = values[0]
	}
	return result
}

func copyQueryMap(values map[string][]string) map[string]string {
	result := make(map[string]string, len(values))
	for key, items := range values {
		if len(items) == 0 {
			continue
		}
		result[key] = items[0]
	}
	return result
}

func copyConfig(cfg map[string]any) map[string]any {
	if len(cfg) == 0 {
		return map[string]any{}
	}
	copied := make(map[string]any, len(cfg))
	for key, value := range cfg {
		copied[key] = value
	}
	return copied
}

func isJSONContentType(contentType string) bool {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

func isTextLikeContentType(contentType string) bool {
	if contentType == "" {
		return true
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	return isJSONContentType(contentType)
}
