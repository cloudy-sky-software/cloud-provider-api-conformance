package main

import (
	"os"
	"strings"
	"testing"
)

func TestProjects(t *testing.T) {
	want, err := os.ReadFile("testdata/projects.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostics strings.Builder
	if code := run([]string{"testdata/projects.yaml"}, &out, &diagnostics); code != 0 || diagnostics.Len() != 0 || out.String() != string(want) {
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
	got := report([]endpoint{
		{"/teams/{team}/keys", "GET", "listKeys"},
		{"/teams/{other}/keys/{id}", "DELETE", "deleteKey"},
		{"/teams/{team}/keys/{id}:disable", "PATCH", "disableKey"},
	})
	if !strings.HasPrefix(got, "Predicted resources:\n  (none)\nUngrouped operations:\n") {
		t.Fatal(got)
	}
}

func TestListWithoutCreate(t *testing.T) {
	got := report([]endpoint{{"/keys", "GET", "listKeys"}, {"/keys/{key}", "DELETE", "deleteKey"}})
	if got != "Predicted resources:\n/keys\n  GET /keys (listKeys)\n  DELETE /keys/{key} (deleteKey)\n" {
		t.Fatal(got)
	}
}
