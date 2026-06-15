package gctx

// ApplyPatch merges a ctxPatch into the canonical ctx map per note §6.1.
func ApplyPatch(ctx map[string]any, patch map[string]any) {
	if len(patch) == 0 {
		return
	}

	for key, patchValue := range patch {
		switch key {
		case "request", "response":
			mergeSection(ctx, key, asMap(patchValue))
		case "state", "user":
			mergeRecord(ctx, key, asMap(patchValue))
		}
	}
}

func mergeSection(ctx map[string]any, sectionKey string, patch map[string]any) {
	if len(patch) == 0 {
		return
	}

	section := ensureMap(ctx, sectionKey)
	for fieldKey, fieldPatch := range patch {
		switch fieldKey {
		case "headers", "query":
			mergeStringMap(ensureMap(section, fieldKey), asMap(fieldPatch))
		case "body":
			section["body"] = fieldPatch
		default:
			section[fieldKey] = fieldPatch
		}
	}
}

func mergeRecord(ctx map[string]any, recordKey string, patch map[string]any) {
	if len(patch) == 0 {
		return
	}

	record := ensureMap(ctx, recordKey)
	for key, value := range patch {
		if value == nil {
			delete(record, key)
			continue
		}
		record[key] = value
	}
}

func mergeStringMap(dest map[string]any, patch map[string]any) {
	for key, value := range patch {
		if value == nil {
			delete(dest, key)
			continue
		}
		dest[key] = value
	}
}

func ensureMap(parent map[string]any, key string) map[string]any {
	existing, ok := parent[key]
	if !ok {
		created := map[string]any{}
		parent[key] = created
		return created
	}

	asMapValue, ok := existing.(map[string]any)
	if !ok {
		created := map[string]any{}
		parent[key] = created
		return created
	}
	return asMapValue
}

func asMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	asMapValue, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return asMapValue
}
