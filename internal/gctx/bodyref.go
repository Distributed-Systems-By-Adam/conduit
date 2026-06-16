package gctx

import (
	"fmt"
	"sync"
)

// bodyRefScheme prefixes every body reference token placed into a ctx snapshot.
const bodyRefScheme = "stream://"

// BodyStore holds request and response bodies that are too large or non-text to
// inline into a ctx snapshot. Each stored body is addressed by an opaque
// reference token (see bodyRefScheme) carried in the snapshot in place of the
// bytes, and resolved back to bytes when the gateway forwards or writes them.
//
// A store is scoped to a single request: the pipeline creates one per request
// and releases it once the response is written, so buffered bodies never
// outlive the request that produced them.
type BodyStore struct {
	mu      sync.Mutex
	bodies  map[string][]byte
	counter int
}

// NewBodyStore creates an empty per-request body store.
func NewBodyStore() *BodyStore {
	return &BodyStore{bodies: map[string][]byte{}}
}

// Put stores body and returns a unique reference token addressing it. The store
// takes ownership of body; callers must not mutate it after the call.
func (store *BodyStore) Put(body []byte) string {
	store.mu.Lock()
	defer store.mu.Unlock()

	store.counter++
	ref := fmt.Sprintf("%s%d", bodyRefScheme, store.counter)
	store.bodies[ref] = body
	return ref
}

// Resolve returns the bytes addressed by ref and whether the ref was known.
func (store *BodyStore) Resolve(ref string) ([]byte, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()

	body, ok := store.bodies[ref]
	return body, ok
}

// Release drops all buffered bodies, freeing them for garbage collection.
func (store *BodyStore) Release() {
	store.mu.Lock()
	defer store.mu.Unlock()

	store.bodies = map[string][]byte{}
}
