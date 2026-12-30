package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPSchemasHaveNoNull(t *testing.T) {
	b, err := json.Marshal(mcpTools)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "null") {
		t.Fatalf("tool list contains null: %s", b)
	}
}
