// Copyright (c) 2026 Cloudy Sky Software

package main

import (
	"maps"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

type recommendation struct {
	Location string `json:"location"`
	Reuse    string `json:"reuse"`
}

func recommend(doc *openapi3.T) []recommendation {
	result := []recommendation{}
	if doc.Components == nil || len(doc.Components.Schemas) == 0 {
		return result
	}
	schemas := doc.Components.Schemas
	// Narrow the search by property count. Keep every matching name in stable order.
	candidates := map[int][]string{}
	for _, name := range slices.Sorted(maps.Keys(schemas)) {
		ref := schemas[name]
		if ref != nil && ref.Ref == "" && ref.Value != nil {
			n := len(ref.Value.Properties)
			if n > 0 {
				candidates[n] = append(candidates[n], name)
			}
		}
	}
	// WalkSchemas visits resolved targets once and escapes JSON Pointer segments.
	doc.WalkSchemas(func(ptr string, ref *openapi3.SchemaRef) error {
		if ref.Ref != "" || (strings.HasPrefix(ptr, "/components/schemas/") && strings.Count(ptr, "/") == 3) {
			return nil
		}
		for _, name := range candidates[len(ref.Value.Properties)] {
			if sameType(ref, schemas[name], map[schemaPair]bool{}) {
				result = append(result, recommendation{ptr, "#/components/schemas/" + name})
			}
		}
		return nil
	})
	return result
}

type schemaPair struct{ left, right *openapi3.Schema }

// Compare declared types, not descriptions, required flags or validation constraints.
// Follow resolved references, remembering pairs to terminate recursive definitions.
func sameType(a, b *openapi3.SchemaRef, seen map[schemaPair]bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := a.Value, b.Value
	if x == nil || y == nil {
		return false
	}
	pair := schemaPair{x, y}
	if seen[pair] {
		return true
	}
	seen[pair] = true
	if len(x.Properties) != len(y.Properties) {
		return false
	}
	for _, s := range []*openapi3.Schema{x, y} {
		if len(s.OneOf)+len(s.AnyOf)+len(s.AllOf)+len(s.PrefixItems) > 0 || s.Not != nil {
			return false
		}
	}
	types := func(s *openapi3.Schema) []string {
		if s.Type.IsEmpty() && len(s.Properties) > 0 {
			return []string{"object"}
		}
		t := slices.Clone(s.Type.Slice())
		slices.Sort(t)
		return t
	}
	xt, yt := types(x), types(y)
	if len(xt) == 0 || !slices.Equal(xt, yt) {
		return false
	}
	for name, prop := range x.Properties {
		if !sameType(prop, y.Properties[name], seen) {
			return false
		}
	}
	return sameType(x.Items, y.Items, seen) && sameType(x.AdditionalProperties.Schema, y.AdditionalProperties.Schema, seen)
}
