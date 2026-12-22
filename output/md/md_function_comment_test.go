package md

import (
	"bytes"
	"strings"
	"testing"

	"github.com/k1LoW/tbls/config"
	"github.com/k1LoW/tbls/schema"
)

func TestOutputFunctionComment(t *testing.T) {
	tests := []struct {
		name       string
		functions  []*schema.Function
		wantHeader string
		wantRows   []string
	}{
		{
			name: "no comments hides the Comment column",
			functions: []*schema.Function{
				{Name: "f1", ReturnType: "int", Arguments: "a integer", Type: "FUNCTION"},
			},
			wantHeader: "| Name | ReturnType | Arguments | Type |",
			wantRows:   []string{"| f1 | int | a integer | FUNCTION |"},
		},
		{
			name: "one comment shows the Comment column for all rows",
			functions: []*schema.Function{
				{Name: "f1", ReturnType: "int", Arguments: "a integer", Type: "FUNCTION"},
				{Name: "f2", ReturnType: "int", Arguments: "", Type: "FUNCTION", Comment: "second"},
			},
			wantHeader: "| Name | ReturnType | Arguments | Type | Comment |",
			wantRows: []string{
				"| f1 | int | a integer | FUNCTION |  |",
				"| f2 | int |  | FUNCTION | second |",
			},
		},
		{
			name: "pipe in comment is escaped",
			functions: []*schema.Function{
				{Name: "f1", ReturnType: "int", Type: "FUNCTION", Comment: "a | b"},
			},
			wantHeader: "| Name | ReturnType | Arguments | Type | Comment |",
			wantRows:   []string{`| f1 | int |  | FUNCTION | a \| b |`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &schema.Schema{Name: "s", Functions: tt.functions}
			if err := s.Repair(); err != nil {
				t.Fatal(err)
			}
			c, err := config.New()
			if err != nil {
				t.Fatal(err)
			}
			c.ER.Skip = true
			buf := new(bytes.Buffer)
			if err := New(c).OutputSchema(buf, s); err != nil {
				t.Fatal(err)
			}
			out := buf.String()
			var lines []string
			for _, ln := range strings.Split(out, "\n") {
				if strings.HasPrefix(ln, "|") {
					lines = append(lines, ln)
				}
			}
			// Keep only the functions table, which is the last table in the output.
			for i, ln := range lines {
				if strings.HasPrefix(ln, "| Name | ReturnType") {
					lines = lines[i:]
					break
				}
			}
			if len(lines) != len(tt.wantRows)+2 {
				t.Fatalf("unexpected table lines %d:\n%s", len(lines), strings.Join(lines, "\n"))
			}
			if lines[0] != tt.wantHeader {
				t.Errorf("header got %q, want %q", lines[0], tt.wantHeader)
			}
			hc := countGFMCells(lines[0])
			for i, want := range tt.wantRows {
				if lines[i+2] != want {
					t.Errorf("row got %q, want %q", lines[i+2], want)
				}
				if got := countGFMCells(lines[i+2]); got != hc {
					t.Errorf("cell count got %d, want %d", got, hc)
				}
			}
		})
	}
}
