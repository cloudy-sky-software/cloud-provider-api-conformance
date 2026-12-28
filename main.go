package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, diagnostics io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(diagnostics, "usage: cloud-provider-api-conformance <openapi.yaml|openapi.json>")
		return 2
	}
	doc, err := openapi3.NewLoader().LoadFromFile(args[0])
	if err != nil {
		fmt.Fprintln(diagnostics, "load:", err)
		return 1
	}
	validationErr := doc.Validate(context.Background())
	endpoints := operations(doc.Paths)
	problems := checkIDs(endpoints)
	// kin-openapi reports only one duplicate pair. Prefer our exhaustive diagnostics.
	var duplicate *openapi3.DuplicateOperationIDError
	if validationErr != nil && !(len(problems) > 0 && errors.As(validationErr, &duplicate)) {
		fmt.Fprintln(diagnostics, "OpenAPI:", validationErr)
	}
	for _, problem := range problems {
		fmt.Fprintln(diagnostics, problem)
	}
	if validationErr != nil || len(problems) > 0 {
		return 1
	}
	if _, err := io.WriteString(out, report(endpoints)); err != nil {
		fmt.Fprintln(diagnostics, "write report:", err)
		return 1
	}
	return 0
}

type endpoint struct{ path, method, id string }

func operations(paths *openapi3.Paths) []endpoint {
	var result []endpoint
	if paths == nil {
		return nil
	}
	for _, path := range paths.Keys() {
		item := paths.Value(path)
		if item == nil {
			continue
		}
		ops := item.Operations()
		for _, method := range slices.Sorted(maps.Keys(ops)) {
			result = append(result, endpoint{path, method, ops[method].OperationID})
		}
	}
	return result
}

func checkIDs(endpoints []endpoint) []string {
	var problems []string
	locations := map[string][]string{}
	for _, e := range endpoints {
		where := e.method + " " + e.path
		if strings.TrimSpace(e.id) == "" {
			problems = append(problems, where+": missing or blank operationId")
			continue
		}
		locations[e.id] = append(locations[e.id], where)
	}
	for _, id := range slices.Sorted(maps.Keys(locations)) {
		if len(locations[id]) > 1 {
			problems = append(problems, fmt.Sprintf("duplicate operationId %q: %s", id, strings.Join(locations[id], ", ")))
		}
	}
	return problems
}

// Require a literal collection segment and exactly one whole ID segment.
// Keep ancestor templates verbatim so different scopes never merge.
var itemPath = regexp.MustCompile(`^(.*/[^/{}:]+)/\{[^/{}]+\}$`)

func report(endpoints []endpoint) string {
	collections := map[string][]endpoint{}
	mutations := map[string][]endpoint{}
	var unmatched []endpoint
	for _, e := range endpoints {
		switch e.method {
		case "GET", "POST":
			collections[e.path] = append(collections[e.path], e)
			continue
		case "PATCH", "PUT", "DELETE":
			if match := itemPath.FindStringSubmatch(e.path); match != nil {
				mutations[match[1]] = append(mutations[match[1]], e)
				continue
			}
		}
		unmatched = append(unmatched, e)
	}
	var b strings.Builder
	write := func(ops []endpoint) {
		for _, e := range ops {
			fmt.Fprintf(&b, "  %s %s (%s)\n", e.method, e.path, e.id)
		}
	}
	b.WriteString("Predicted resources:\n")
	count := 0
	for _, path := range slices.Sorted(maps.Keys(collections)) {
		if len(mutations[path]) == 0 {
			unmatched = append(unmatched, collections[path]...)
			continue
		}
		fmt.Fprintln(&b, path)
		write(collections[path])
		write(mutations[path])
		delete(mutations, path)
		count++
	}
	if count == 0 {
		b.WriteString("  (none)\n")
	}
	for _, ops := range mutations {
		unmatched = append(unmatched, ops...)
	}
	if len(unmatched) > 0 {
		slices.SortFunc(unmatched, func(a, b endpoint) int {
			if a.path != b.path {
				return strings.Compare(a.path, b.path)
			}
			return strings.Compare(a.method, b.method)
		})
		b.WriteString("Ungrouped operations:\n")
		write(unmatched)
	}
	return b.String()
}
