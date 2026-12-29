// Copyright (c) 2026 Cloudy Sky Software

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestProjects(t *testing.T) {
	fixture, err := os.ReadFile("testdata/projects.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, want, _ := strings.Cut(string(fixture), "\n\n") // Skip the fixture license header.
	var out, diagnostics strings.Builder
	if code := run([]string{"testdata/projects.yaml"}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 || out.String() != want {
		t.Fatalf("exit %d, stderr %q, report:\n%s\nwant:\n%s", code, diagnostics.String(), out.String(), want)
	}
}

func TestFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		code     int
		messages []string
	}{
		{"usage", nil, 2, []string{"usage:"}},
		{"load", []string{"testdata/missing.yaml"}, 1, []string{"load:"}},
		{"validation", []string{"testdata/invalid.json"}, 1, []string{"OpenAPI:", "responses"}},
		{"ids", []string{"testdata/ids.yaml"}, 1, []string{
			"HEAD /extras: missing or blank operationId",
			"OPTIONS /widgets: missing or blank operationId",
			`duplicate operationId "duplicate": GET /extras, GET /widgets, POST /widgets`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diagnostics strings.Builder
			if code := run(tc.args, &out, &diagnostics); code != tc.code || out.Len() != 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), diagnostics.String())
			}
			for _, msg := range tc.messages {
				if !strings.Contains(diagnostics.String(), msg) {
					t.Errorf("missing %q in %q", msg, diagnostics.String())
				}
			}
		})
	}
}

func TestNoMatchingMember(t *testing.T) {
	var result diagnosticReport
	result.group([]endpoint{
		{Path: "/teams/{team}/keys", Method: "GET", ID: "listKeys"},
		{Path: "/teams/{other}/keys/{id}", Method: "DELETE", ID: "deleteKey"},
		{Path: "/teams/{team}/keys/{id}:disable", Method: "PATCH", ID: "disableKey"},
	})
	got := result.text()
	if !strings.HasPrefix(got, "Predicted resources:\n  (none)\nUngrouped operations:\n") {
		t.Fatal(got)
	}
}

func TestListWithoutCreate(t *testing.T) {
	var result diagnosticReport
	result.group([]endpoint{{Path: "/keys", Method: "GET", ID: "listKeys"}, {Path: "/keys/{key}", Method: "DELETE", ID: "deleteKey"}})
	got := result.text()
	if got != "Predicted resources:\n/keys\n  GET /keys (listKeys)\n  DELETE /keys/{key} (deleteKey)\n" {
		t.Fatal(got)
	}
}

func TestDiagnosticReport(t *testing.T) {
	for _, tc := range []struct {
		file                      string
		code, problems, resources int
	}{
		{"projects.yaml", 0, 0, 2},
		{"reuse.yaml", 0, 0, 0},
		{"ids.yaml", 1, 3, 0},
		{"invalid.json", 1, 1, 0},
		{"missing.yaml", 1, 1, 0},
	} {
		t.Run(tc.file, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "report.json")
			var out, diagnostics strings.Builder
			if code := run([]string{"-report", dest, "testdata/" + tc.file}, &out, &diagnostics); code != tc.code {
				t.Fatalf("exit %d: %s", code, diagnostics.String())
			}
			data, err := os.ReadFile(dest)
			if err != nil {
				t.Fatal(err)
			}
			var got diagnosticReport
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Errors) != tc.problems || len(got.Resources) != tc.resources {
				t.Fatalf("unexpected report: %s", data)
			}
			if tc.file == "reuse.yaml" {
				want := []recommendation{
					{"/components/schemas/Customer/properties/home", "#/components/schemas/Address"},
					{"/paths/~1addresses/post/requestBody/content/application~1json/schema", "#/components/schemas/Address"},
					{"/paths/~1addresses/post/responses/200/content/application~1json/schema/items", "#/components/schemas/Node"},
				}
				if !slices.Equal(got.Recommendations, want) || !strings.Contains(out.String(), "reuse #/components/schemas/Address") {
					t.Fatalf("unexpected recommendations: %s", data)
				}
			}
		})
	}
}

func TestProtectInput(t *testing.T) {
	input := filepath.Join(t.TempDir(), "input.yaml")
	if err := os.WriteFile(input, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics strings.Builder
	if code := run([]string{"-report", input, input}, &out, &diagnostics); code != 1 || !strings.Contains(diagnostics.String(), "overwrite") {
		t.Fatalf("exit %d: %s", code, diagnostics.String())
	}
}

func TestStandaloneReport(t *testing.T) {
	for _, tc := range []struct {
		input string
		code  int
	}{
		{"projects.yaml", 0}, {"ids.yaml", 1}, {"reuse.yaml", 0}, {"missing.yaml", 1},
	} {
		t.Run(tc.input, func(t *testing.T) {
			dir := t.TempDir()
			htmlPath, jsonPath := filepath.Join(dir, "report.html"), filepath.Join(dir, "report.json")
			var stdout, stderr strings.Builder
			if got := run([]string{"-html", htmlPath, "-report", jsonPath, filepath.Join("testdata", tc.input)}, &stdout, &stderr); got != tc.code {
				t.Fatalf("exit %d: %s", got, stderr.String())
			}
			content, err := os.ReadFile(htmlPath)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(jsonPath)
			if err != nil {
				t.Fatal(err)
			}
			_, rest, found := strings.Cut(string(content), `<script type="application/json" id="diagnostics">`)
			embedded, _, closed := strings.Cut(rest, "</script>")
			var compact bytes.Buffer
			if err := json.Compact(&compact, data); err != nil {
				t.Fatal(err)
			}
			if !found || !closed || strings.TrimSpace(embedded) != compact.String() {
				t.Fatal("embedded data differs from JSON file")
			}
		})
	}
}

func TestReportEscaping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.html")
	injection := `</script><img src=x onerror="alert(1)">`
	report := diagnosticReport{Errors: []string{injection}}
	if err := report.writeReports("input.yaml", "", path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "<img") || !strings.Contains(string(data), `\u003c/script\u003e`) {
		t.Fatal("unescaped HTML in embedded data")
	}
}

func TestReportPaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.yaml")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	var report diagnosticReport
	if report.writeReports(path, "", path) == nil || report.writeReports("other.yaml", path, path) == nil {
		t.Fatal("expected path collision error")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal("file changed after path collision")
	}
}

func TestActionInvokeCandidates(t *testing.T) {
	ops := []endpoint{
		{Path: "/start", Method: "POST"}, {Path: "/start", Method: "OPTIONS"},
		{Path: "/stop", Method: "PATCH"}, {Path: "/clear", Method: "DELETE"}, {Path: "/finish", Method: "PUT"},
		{Path: "/multi", Method: "POST"}, {Path: "/multi", Method: "PATCH"},
		{Path: "/read", Method: "GET"}, {Path: "/read", Method: "PUT"},
		{Path: "/users", Method: "POST"}, {Path: "/users/{id}", Method: "GET"},
		{Path: "/keys", Method: "POST"}, {Path: "/keys/{id}", Method: "DELETE"},
	}
	var report diagnosticReport
	report.group(ops)
	var got []string
	for _, op := range report.Ungrouped {
		if op.ActionInvokeCandidate {
			got = append(got, op.Method+" "+op.Path)
		}
	}
	want := []string{"DELETE /clear", "PUT /finish", "POST /start", "PATCH /stop"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, op := range report.Resources["/keys"] {
		if op.ActionInvokeCandidate {
			t.Errorf("grouped operation tagged: %+v", op)
		}
	}
}

func TestSpecStatsJSON(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  *apiSpecStats
	}{
		{"stats.yaml", &apiSpecStats{
			PathCount: 1, SchemaCount: 2,
			ServerURLs: []string{"https://{region}.example.com/v1", "/v2"},
			SecuritySchemes: []securityScheme{
				{Name: "Key", Type: "apiKey"},
				{Name: "Token", Type: "http", Scheme: "bearer"},
			},
		}},
		{"ids.yaml", &apiSpecStats{PathCount: 2, ServerURLs: []string{}, SecuritySchemes: []securityScheme{}}},
		{"missing.yaml", nil},
	} {
		t.Run(tc.input, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "stats.json")
			input := filepath.Join("testdata", tc.input)
			if err := analyze(input).writeReports(input, path, ""); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Stats *apiSpecStats `json:"apiSpecStats"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Stats, tc.want) {
				t.Fatalf("got %+v, want %+v", got.Stats, tc.want)
			}
		})
	}
}
