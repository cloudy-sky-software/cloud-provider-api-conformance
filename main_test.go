// Copyright (c) 2026 Cloudy Sky Software

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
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
		{"/teams/{team}/keys", "GET", "listKeys"},
		{"/teams/{other}/keys/{id}", "DELETE", "deleteKey"},
		{"/teams/{team}/keys/{id}:disable", "PATCH", "disableKey"},
	})
	got := result.text()
	if !strings.HasPrefix(got, "Predicted resources:\n  (none)\nUngrouped operations:\n") {
		t.Fatal(got)
	}
}

func TestListWithoutCreate(t *testing.T) {
	var result diagnosticReport
	result.group([]endpoint{{"/keys", "GET", "listKeys"}, {"/keys/{key}", "DELETE", "deleteKey"}})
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
