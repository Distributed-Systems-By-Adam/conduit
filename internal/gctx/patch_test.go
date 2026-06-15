package gctx

import "testing"

func TestApplyPatchMergesRequestHeaders(t *testing.T) {
	ctx := map[string]any{
		"request": map[string]any{
			"method": "GET",
			"path":   "/api/users",
			"headers": map[string]any{
				"accept":        "application/json",
				"x-existing":    "keep",
				"x-to-remove":   "gone",
			},
			"query": map[string]any{},
		},
		"state": map[string]any{},
	}

	patch := map[string]any{
		"request": map[string]any{
			"headers": map[string]any{
				"x-existing":  "keep",
				"x-added":     "new",
				"x-to-remove": nil,
			},
		},
	}

	ApplyPatch(ctx, patch)

	headers := ctx["request"].(map[string]any)["headers"].(map[string]any)
	if headers["x-added"] != "new" {
		t.Fatalf("x-added = %v, want new", headers["x-added"])
	}
	if _, ok := headers["x-to-remove"]; ok {
		t.Fatal("x-to-remove should be deleted")
	}
	if headers["accept"] != "application/json" {
		t.Fatalf("accept = %v, want application/json", headers["accept"])
	}
}

func TestApplyPatchReplacesBodyWholesale(t *testing.T) {
	ctx := map[string]any{
		"request": map[string]any{
			"body": map[string]any{"name": "alice"},
		},
	}

	patch := map[string]any{
		"request": map[string]any{
			"body": map[string]any{"name": "bob", "role": "admin"},
		},
	}

	ApplyPatch(ctx, patch)

	body := ctx["request"].(map[string]any)["body"].(map[string]any)
	if body["name"] != "bob" {
		t.Fatalf("name = %v, want bob", body["name"])
	}
	if body["role"] != "admin" {
		t.Fatalf("role = %v, want admin", body["role"])
	}
}

func TestApplyPatchStateNullDeletesKey(t *testing.T) {
	ctx := map[string]any{
		"state": map[string]any{
			"keep":   true,
			"remove": "gone",
		},
	}

	patch := map[string]any{
		"state": map[string]any{
			"remove": nil,
			"added":  "yes",
		},
	}

	ApplyPatch(ctx, patch)

	state := ctx["state"].(map[string]any)
	if _, ok := state["remove"]; ok {
		t.Fatal("remove should be deleted")
	}
	if state["added"] != "yes" {
		t.Fatalf("added = %v, want yes", state["added"])
	}
	if state["keep"] != true {
		t.Fatalf("keep = %v, want true", state["keep"])
	}
}

func TestApplyPatchReplacesArrayWholesale(t *testing.T) {
	ctx := map[string]any{
		"state": map[string]any{
			"tags": []any{"a", "b"},
		},
	}

	patch := map[string]any{
		"state": map[string]any{
			"tags": []any{"x", "y", "z"},
		},
	}

	ApplyPatch(ctx, patch)

	tags := ctx["state"].(map[string]any)["tags"].([]any)
	if len(tags) != 3 || tags[0] != "x" {
		t.Fatalf("tags = %v, want [x y z]", tags)
	}
}

func TestApplyPatchMergesResponseStatus(t *testing.T) {
	ctx := map[string]any{
		"response": map[string]any{
			"status": float64(200),
			"headers": map[string]any{
				"content-type": "application/json",
			},
		},
	}

	patch := map[string]any{
		"response": map[string]any{
			"status": float64(201),
			"headers": map[string]any{
				"x-response": "patched",
			},
		},
	}

	ApplyPatch(ctx, patch)

	response := ctx["response"].(map[string]any)
	if response["status"] != float64(201) {
		t.Fatalf("status = %v, want 201", response["status"])
	}
	headers := response["headers"].(map[string]any)
	if headers["content-type"] != "application/json" {
		t.Fatal("existing response header should be preserved")
	}
	if headers["x-response"] != "patched" {
		t.Fatalf("x-response = %v, want patched", headers["x-response"])
	}
}
