// Copyright (c) 2026 Cloudy Sky Software

package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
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
	flags := flag.NewFlagSet("cloud-provider-api-conformance", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	dest := flags.String("report", "", "JSON diagnostic report path")
	html := flags.String("html", "", "standalone HTML report path")
	flags.Usage = func() {
		fmt.Fprintln(diagnostics, "usage: cloud-provider-api-conformance [-report report.json] [-html report.html] <openapi.yaml|openapi.json>")
	}
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	input := flags.Arg(0)
	result := analyze(input)
	for _, problem := range result.Errors {
		fmt.Fprintln(diagnostics, problem)
	}
	if err := result.writeReports(input, *dest, *html); err != nil {
		fmt.Fprintln(diagnostics, "write report:", err)
		return 1
	}
	if len(result.Errors) > 0 {
		return 1
	}
	if _, err := io.WriteString(out, result.text()); err != nil {
		fmt.Fprintln(diagnostics, "write report:", err)
		return 1
	}
	return 0
}

type securityScheme struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Scheme string `json:"scheme,omitempty"`
}

type apiSpecStats struct {
	PathCount       int              `json:"pathCount"`
	SchemaCount     int              `json:"schemaCount"`
	ServerURLs      []string         `json:"serverUrls"`
	SecuritySchemes []securityScheme `json:"securitySchemes"`
}

// Count declared entries before validation, not inferred resources or inline types.
func specStats(doc *openapi3.T) *apiSpecStats {
	stats := &apiSpecStats{PathCount: doc.Paths.Len(), ServerURLs: []string{}, SecuritySchemes: []securityScheme{}}
	for _, server := range doc.Servers {
		if server != nil && server.URL != "" {
			stats.ServerURLs = append(stats.ServerURLs, server.URL)
		}
	}
	if doc.Components == nil {
		return stats
	}
	stats.SchemaCount = len(doc.Components.Schemas)
	schemes := doc.Components.SecuritySchemes
	for _, name := range slices.Sorted(maps.Keys(schemes)) {
		item := securityScheme{Name: name}
		if ref := schemes[name]; ref != nil && ref.Value != nil {
			item.Type = ref.Value.Type
			item.Scheme = ref.Value.Scheme
		}
		stats.SecuritySchemes = append(stats.SecuritySchemes, item)
	}
	return stats
}

type diagnosticReport struct {
	SpecStats       *apiSpecStats         `json:"apiSpecStats,omitempty"`
	Errors          []string              `json:"errors"`
	Recommendations []recommendation      `json:"recommendations"`
	Resources       map[string][]endpoint `json:"resources"`
	Ungrouped       []endpoint            `json:"ungrouped"`
}

//go:embed templates/report.html
var templates embed.FS

var viewer = template.Must(template.ParseFS(templates, "templates/report.html"))

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	x, _ := os.Stat(a)
	y, _ := os.Stat(b)
	return a == b || (x != nil && y != nil && os.SameFile(x, y))
}

func (r diagnosticReport) writeReports(input, jsonPath, htmlPath string) error {
	if jsonPath == "" && htmlPath == "" {
		return nil
	}
	if sameFile(jsonPath, htmlPath) {
		return errors.New("JSON and HTML reports need different paths")
	}
	if sameFile(input, jsonPath) || sameFile(input, htmlPath) {
		return errors.New("report would overwrite the input")
	}
	if jsonPath != "" {
		data, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(jsonPath, append(data, '\n'), 0644); err != nil {
			return err
		}
	}
	if htmlPath != "" {
		// Check after JSON creation so aliases to a newly created file are caught.
		if sameFile(jsonPath, htmlPath) {
			return errors.New("JSON and HTML reports need different paths")
		}
		// Pass the report as structured data so html/template applies JSON escaping.
		var page bytes.Buffer
		if err := viewer.Execute(&page, r); err != nil {
			return err
		}
		return os.WriteFile(htmlPath, page.Bytes(), 0644)
	}
	return nil
}

func analyze(input string) diagnosticReport {
	result := diagnosticReport{
		Errors: []string{}, Recommendations: []recommendation{},
		Resources: map[string][]endpoint{}, Ungrouped: []endpoint{},
	}
	doc, err := openapi3.NewLoader().LoadFromFile(input)
	if err != nil {
		result.Errors = append(result.Errors, "load: "+err.Error())
		return result
	}
	result.SpecStats = specStats(doc)
	validationErr := doc.Validate(context.Background())
	endpoints := operations(doc.Paths)
	problems := checkIDs(endpoints)
	// kin-openapi reports only one duplicate pair. Prefer our exhaustive diagnostics.
	var duplicate *openapi3.DuplicateOperationIDError
	if validationErr != nil && !(len(problems) > 0 && errors.As(validationErr, &duplicate)) {
		result.Errors = append(result.Errors, "OpenAPI: "+validationErr.Error())
	}
	result.Errors = append(result.Errors, problems...)
	if len(result.Errors) == 0 {
		result.Recommendations = recommend(doc)
		result.group(endpoints)
	}
	return result
}

type endpoint struct {
	Path                  string `json:"path"`
	Method                string `json:"method"`
	ID                    string `json:"operationId"`
	ActionInvokeCandidate bool   `json:"actionInvokeCandidate,omitempty"`
}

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
			result = append(result, endpoint{Path: path, Method: method, ID: ops[method].OperationID})
		}
	}
	return result
}

func checkIDs(endpoints []endpoint) []string {
	var problems []string
	locations := map[string][]string{}
	for _, e := range endpoints {
		where := e.Method + " " + e.Path
		if strings.TrimSpace(e.ID) == "" {
			problems = append(problems, where+": missing or blank operationId")
			continue
		}
		locations[e.ID] = append(locations[e.ID], where)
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

func (r *diagnosticReport) group(endpoints []endpoint) {
	collections := map[string][]endpoint{}
	mutations := map[string][]endpoint{}
	r.Resources = map[string][]endpoint{}
	unmatched := []endpoint{}
	for _, e := range endpoints {
		switch e.Method {
		case "GET", "POST":
			collections[e.Path] = append(collections[e.Path], e)
			continue
		case "PATCH", "PUT", "DELETE":
			if match := itemPath.FindStringSubmatch(e.Path); match != nil {
				mutations[match[1]] = append(mutations[match[1]], e)
				continue
			}
		}
		unmatched = append(unmatched, e)
	}
	for _, path := range slices.Sorted(maps.Keys(collections)) {
		if len(mutations[path]) == 0 {
			unmatched = append(unmatched, collections[path]...)
			continue
		}
		r.Resources[path] = append(collections[path], mutations[path]...)
		delete(mutations, path)
	}
	for _, ops := range mutations {
		unmatched = append(unmatched, ops...)
	}
	slices.SortFunc(unmatched, func(a, b endpoint) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return strings.Compare(a.Method, b.Method)
	})
	markActionInvokes(endpoints, unmatched)
	r.Ungrouped = unmatched
}

// Pulschema checks generated tokens, which we don't have. Approximate the
// one-mutation/no-read rule by path, including item reads under a collection.
func markActionInvokes(all, ungrouped []endpoint) {
	reads := map[string]bool{}
	mutations := map[string]int{}
	for _, op := range all {
		switch op.Method {
		case "GET":
			reads[op.Path] = true
			if match := itemPath.FindStringSubmatch(op.Path); match != nil {
				reads[match[1]] = true
			}
		case "POST", "PATCH", "PUT", "DELETE":
			mutations[op.Path]++
		}
	}
	for i, op := range ungrouped {
		switch op.Method {
		case "POST", "PATCH", "PUT", "DELETE":
			ungrouped[i].ActionInvokeCandidate = !reads[op.Path] && mutations[op.Path] == 1
		}
	}
}

func (r diagnosticReport) text() string {
	var b strings.Builder
	write := func(ops []endpoint) {
		for _, e := range ops {
			fmt.Fprintf(&b, "  %s %s (%s)", e.Method, e.Path, e.ID)
			if e.ActionInvokeCandidate {
				b.WriteString(" [action invoke candidate]")
			}
			b.WriteByte('\n')
		}
	}
	b.WriteString("Predicted resources:\n")

	for _, path := range slices.Sorted(maps.Keys(r.Resources)) {
		fmt.Fprintln(&b, path)
		write(r.Resources[path])
	}
	if len(r.Resources) == 0 {
		b.WriteString("  (none)\n")
	}
	if len(r.Ungrouped) > 0 {
		b.WriteString("Ungrouped operations:\n")
		write(r.Ungrouped)
	}
	if len(r.Recommendations) > 0 {
		b.WriteString("Recommendations:\n")
		for _, rec := range r.Recommendations {
			fmt.Fprintf(&b, "  %s: reuse %s\n", rec.Location, rec.Reuse)
		}
	}
	return b.String()
}
