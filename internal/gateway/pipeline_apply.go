package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"conduit/internal/config"
	"conduit/internal/gctx"
	"conduit/internal/ipc"
)

var errInvalidForwardTarget = pipelineError("forward target must include scheme and host")

type pipelineError string

func (err pipelineError) Error() string {
	return string(err)
}

func applyRequestFromCtx(request *http.Request, ctx map[string]any, store *gctx.BodyStore) error {
	requestSection, ok := ctx["request"].(map[string]any)
	if !ok {
		return nil
	}

	if method, ok := requestSection["method"].(string); ok && method != "" {
		request.Method = method
	}
	if path, ok := requestSection["path"].(string); ok && path != "" {
		request.URL.Path = path
	}
	if query, ok := requestSection["query"].(map[string]any); ok {
		request.URL.RawQuery = encodeQuery(query)
	}
	if headers, ok := requestSection["headers"].(map[string]any); ok {
		applyHeadersToRequest(request, headers)
	}
	if body, hasBody := requestSection["body"]; hasBody {
		return setRequestBody(request, body)
	}
	return applyBodyRefToRequest(request, requestSection, store)
}

// applyBodyRefToRequest restores an offloaded request body from store when the
// snapshot carries only a bodyRef. An unknown ref is left untouched, since the
// original body reader was already restored when the snapshot was built.
func applyBodyRefToRequest(
	request *http.Request,
	requestSection map[string]any,
	store *gctx.BodyStore,
) error {
	ref, ok := requestSection["bodyRef"].(string)
	if !ok || ref == "" {
		return nil
	}
	body, found := store.Resolve(ref)
	if !found {
		return nil
	}
	return setRequestBody(request, body)
}

func encodeQuery(query map[string]any) string {
	values := url.Values{}
	for key, value := range query {
		text, isString := value.(string)
		if isString {
			values.Set(key, text)
		}
	}
	return values.Encode()
}

func applyHeadersToRequest(request *http.Request, headers map[string]any) {
	for key, value := range headers {
		text, ok := value.(string)
		if !ok {
			continue
		}
		request.Header.Set(key, text)
	}
}

func setRequestBody(request *http.Request, body any) error {
	payload, err := encodeBody(body)
	if err != nil {
		return err
	}
	request.Body = io.NopCloser(bytes.NewReader(payload))
	request.ContentLength = int64(len(payload))
	return nil
}

func encodeBody(body any) ([]byte, error) {
	switch typed := body.(type) {
	case string:
		return []byte(typed), nil
	case []byte:
		return typed, nil
	default:
		return json.Marshal(body)
	}
}

func writeRejectResponse(
	writer http.ResponseWriter,
	ctx map[string]any,
	reject *ipc.RejectInfo,
	store *gctx.BodyStore,
) {
	overlayRejectOntoCtx(ctx, reject)
	writeResponseFromCtx(writer, ctx, nil, store)
}

func overlayRejectOntoCtx(ctx map[string]any, reject *ipc.RejectInfo) {
	if reject == nil {
		return
	}

	response, ok := ctx["response"].(map[string]any)
	if !ok {
		response = map[string]any{"headers": map[string]any{}}
		ctx["response"] = response
	}
	if reject.Status > 0 {
		response["status"] = reject.Status
	}
	if reject.Message != "" {
		response["body"] = reject.Message
	}
}

func writeResponseFromCtx(
	writer http.ResponseWriter,
	ctx map[string]any,
	rawBody []byte,
	store *gctx.BodyStore,
) {
	responseSection, ok := ctx["response"].(map[string]any)
	if !ok {
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(rawBody)
		return
	}

	status := statusFromCtx(responseSection)
	headers := headersFromCtx(responseSection)
	for key, value := range headers {
		writer.Header().Set(key, value)
	}

	body := bodyBytesFromCtx(responseSection, rawBody, store)
	writer.WriteHeader(status)
	if len(body) > 0 {
		_, _ = writer.Write(body)
	}
}

func statusFromCtx(response map[string]any) int {
	statusValue, ok := response["status"]
	if !ok {
		return http.StatusOK
	}
	switch typed := statusValue.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	default:
		return http.StatusOK
	}
}

func headersFromCtx(response map[string]any) map[string]string {
	rawHeaders, ok := response["headers"].(map[string]any)
	if !ok {
		return map[string]string{}
	}
	headers := make(map[string]string, len(rawHeaders))
	for key, value := range rawHeaders {
		text, isString := value.(string)
		if isString {
			headers[key] = text
		}
	}
	return headers
}

func bodyBytesFromCtx(response map[string]any, fallback []byte, store *gctx.BodyStore) []byte {
	if body, ok := response["body"]; ok {
		encoded, err := encodeBody(body)
		if err == nil {
			return encoded
		}
	}
	if resolved, ok := resolveResponseBodyRef(response, store); ok {
		return resolved
	}
	if len(fallback) > 0 {
		return fallback
	}
	return nil
}

// resolveResponseBodyRef returns the offloaded response body addressed by the
// snapshot's bodyRef, when present and known to store.
func resolveResponseBodyRef(response map[string]any, store *gctx.BodyStore) ([]byte, bool) {
	ref, ok := response["bodyRef"].(string)
	if !ok || ref == "" {
		return nil, false
	}
	return store.Resolve(ref)
}

func matchedRouteFromForward(
	target string,
	route config.Route,
	forwardCfg *config.ForwardConfig,
) (*MatchedRoute, error) {
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return nil, err
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return nil, errInvalidForwardTarget
	}
	if err := validateForwardTarget(parsed, forwardConfigOrDefault(forwardCfg)); err != nil {
		return nil, err
	}
	return &MatchedRoute{
		Route:    route,
		Upstream: parsed,
	}, nil
}
