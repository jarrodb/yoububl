package apispec

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalize(t *testing.T) {
	t.Parallel()

	doc := map[string]any{
		"components": map[string]any{"schemas": map[string]any{
			"Color": map[string]any{"type": "string", "enum": []any{"red", "blue"}},
			"Box": map[string]any{"type": "object", "properties": map[string]any{
				"color": map[string]any{"$ref": "#/components/schemas/Color", "description": "d"},
				"size":  map[string]any{"type": "integer", "maximum": float64(1048576), "default": nil, "examples": []any{1}},
				"label": map[string]any{"anyOf": []any{map[string]any{"type": "null"}, map[string]any{"type": "string"}}},
				"owner": map[string]any{"anyOf": []any{map[string]any{"type": "null"}, map[string]any{"$ref": "#/components/schemas/Box"}}},
			}},
		}},
	}
	normalize(doc)

	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	assert.NotContains(t, schemas, "Color", "a non-object schema is inlined, not kept")
	props := schemas["Box"].(map[string]any)["properties"].(map[string]any)

	assert.Equal(t, map[string]any{"type": "string", "enum": []any{"red", "blue"}, "description": "d"}, props["color"])
	assert.Equal(t, map[string]any{"type": "integer", "maximum": int64(1048576)}, props["size"], "default null and examples dropped, whole number is an integer")
	assert.Equal(t, map[string]any{"type": []any{"null", "string"}}, props["label"], "nullable plain schema folds into its type")
	assert.Contains(t, props["owner"], "anyOf", "a nullable reference stays anyOf")
}
