package metadata

import (
	"reflect"
	"testing"
)

func TestAddReindexOutcome(t *testing.T) {
	ref := &reindexRef{ExecutionID: "exec-1"}
	tests := []struct {
		name   string
		rx     *reindexRef
		failed bool
		want   map[string]any
	}{
		{"queued", ref, false, map[string]any{"ok": true, "reindex": ref}},
		{"failed", nil, true, map[string]any{"ok": true, "reindex_failed": true}},
		{"nothing to do", nil, false, map[string]any{"ok": true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := map[string]any{"ok": true}
			addReindexOutcome(out, tc.rx, tc.failed)
			if !reflect.DeepEqual(out, tc.want) {
				t.Fatalf("got %v, want %v", out, tc.want)
			}
		})
	}
}
