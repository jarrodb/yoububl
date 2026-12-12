package apispec

import (
	"math"
	"slices"
	"strings"
)

// normalize applies the document rules reflection does not:
//
//   - Component schemas that are not objects (named string enums, UUID,
//     time) are inlined where they are referenced, as the contract writes them.
//   - No schema carries `default: null`, and no `examples` (reflection
//     invents them).
//   - anyOf [{type: null}, X] with X a plain schema becomes X with null in
//     its type, the contract's form for a nullable field.
//   - Whole numbers are integers. JSON decoding makes every number a float,
//     which YAML writes with an exponent from a million up
//     (maxLength: 1.048576e+06).
func normalize(doc map[string]any) {
	wholeNumbers(doc)
	comps, _ := doc["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	inline := map[string]any{}
	for name, s := range schemas {
		if m, ok := s.(map[string]any); ok && !isObject(m) {
			inline["#/components/schemas/"+name] = m
		}
	}
	for ref := range inline {
		delete(schemas, strings.TrimPrefix(ref, "#/components/schemas/"))
	}
	walk(doc, func(m map[string]any) {
		if ref, ok := m["$ref"].(string); ok {
			if target, ok := inline[ref].(map[string]any); ok {
				delete(m, "$ref")
				for k, v := range target {
					if _, set := m[k]; !set {
						m[k] = deepCopy(v)
					}
				}
			}
		}
		if d, ok := m["default"]; ok && d == nil {
			delete(m, "default")
		}
		delete(m, "examples")
		foldNullable(m)
	})
}

// wholeNumbers replaces, in place, every float in v that holds a whole
// number with the integer.
func wholeNumbers(v any) {
	whole := func(c any) (int64, bool) {
		f, ok := c.(float64)
		if !ok || f != math.Trunc(f) || math.Abs(f) >= 1<<53 {
			return 0, false
		}
		return int64(f), true
	}
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			if n, ok := whole(c); ok {
				x[k] = n
				continue
			}
			wholeNumbers(c)
		}
	case []any:
		for i, c := range x {
			if n, ok := whole(c); ok {
				x[i] = n
				continue
			}
			wholeNumbers(c)
		}
	}
}

func isObject(m map[string]any) bool {
	if _, ok := m["properties"]; ok {
		return true
	}
	if t, ok := m["type"].(string); ok {
		return t == "object"
	}
	if ts, ok := m["type"].([]any); ok {
		return slices.Contains(ts, any("object"))
	}
	_, composed := m["oneOf"]
	return composed
}

func walk(v any, fn func(map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		fn(x)
		for _, c := range x {
			walk(c, fn)
		}
	case []any:
		for _, c := range x {
			walk(c, fn)
		}
	}
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, c := range x {
			out[k] = deepCopy(c)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, c := range x {
			out[i] = deepCopy(c)
		}
		return out
	}
	return v
}

// foldNullable turns anyOf [{type: null}, X] into X plus null, when X is a
// plain (inlined, non-reference) schema. Siblings of anyOf (description)
// are kept.
func foldNullable(m map[string]any) {
	list, ok := m["anyOf"].([]any)
	if !ok || len(list) != 2 {
		return
	}
	var other map[string]any
	hasNull := false
	for _, v := range list {
		s, _ := v.(map[string]any)
		if s == nil {
			return
		}
		if s["type"] == "null" && len(s) == 1 {
			hasNull = true
			continue
		}
		other = s
	}
	if !hasNull || other == nil {
		return
	}
	if _, ref := other["$ref"]; ref {
		return
	}
	delete(m, "anyOf")
	for k, v := range other {
		if _, set := m[k]; !set {
			m[k] = v
		}
	}
	switch t := m["type"].(type) {
	case string:
		m["type"] = []any{"null", t}
	case []any:
		if !slices.Contains(t, any("null")) {
			m["type"] = append([]any{"null"}, t...)
		}
	}
}
