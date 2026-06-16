package gctx

import (
	"encoding/json"
	"net/http"
)

// AttachResponse fills ctx["response"] from an upstream HTTP response using body
// threshold rules. Large or binary bodies are offloaded to store and referenced
// by token instead of being inlined; a nil store falls back to an unresolvable token.
func AttachResponse(
	ctx map[string]any,
	status int,
	headers http.Header,
	body []byte,
	threshold int,
	store *BodyStore,
) {
	if threshold <= 0 {
		threshold = defaultBodyThresholdBytes
	}
	if store == nil {
		store = NewBodyStore()
	}

	response := map[string]any{
		"headers": copyHeaderMap(headers),
	}
	if status > 0 {
		response["status"] = status
	}

	attachResponseBody(response, body, headers.Get("Content-Type"), threshold, store)
	ctx["response"] = response
}

func attachResponseBody(
	response map[string]any,
	body []byte,
	contentType string,
	threshold int,
	store *BodyStore,
) {
	if len(body) == 0 {
		return
	}

	if len(body) > threshold || !isTextLikeContentType(contentType) {
		response["bodyRef"] = store.Put(body)
		response["bodySize"] = int64(len(body))
		response["contentType"] = contentType
		return
	}

	if isJSONContentType(contentType) {
		var parsed any
		if err := json.Unmarshal(body, &parsed); err == nil {
			response["body"] = parsed
			return
		}
	}

	response["body"] = string(body)
}
