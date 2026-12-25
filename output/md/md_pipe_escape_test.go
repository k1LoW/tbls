package md

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"

	"github.com/k1LoW/tbls/config"
	"github.com/k1LoW/tbls/schema"
)

// countGFMCells returns the number of cells in a GFM table row by counting
// pipe delimiters that are not backslash-escaped. A literal pipe inside a cell
// must be written as "\|"; an unescaped "|" always starts a new cell.
func countGFMCells(row string) int {
	row = strings.TrimSpace(row)
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	n := 1
	for i := 0; i < len(row); i++ {
		if row[i] == '\\' {
			i++
			continue
		}
		if row[i] == '|' {
			n++
		}
	}
	return n
}

func assertGFMRow(t *testing.T, out, header, prefix, want string) {
	t.Helper()
	var dataRow string
	for _, ln := range strings.Split(out, "\n") {
		l := strings.TrimSpace(ln)
		if strings.HasPrefix(l, prefix) {
			dataRow = l
			break
		}
	}
	if dataRow == "" {
		t.Fatalf("could not locate data row in output:\n%s", out)
	}
	if dataRow != want {
		t.Errorf("row got %q, want %q", dataRow, want)
	}
	if got, want := countGFMCells(dataRow), countGFMCells(header); got != want {
		t.Errorf("GFM cell count got %d, want %d (a raw '|' splits the cell)\nrow: %s", got, want, dataRow)
	}
}

// A column's Comment is escaped with mdEscRep, but the Name, Type and Default
// cells on the same row are written raw. A pipe in one of those cells adds an
// extra column and breaks the GFM table.
func TestOutputTablePipeInColumnCells(t *testing.T) {
	col := &schema.Column{
		Name:    "status",
		Type:    "text",
		Default: sql.NullString{String: "'a|b'", Valid: true},
		Comment: "one | two",
	}
	tbl := &schema.Table{
		Name:    "events",
		Columns: []*schema.Column{col},
	}
	s := &schema.Schema{Name: "s", Tables: []*schema.Table{tbl}}
	if err := s.Repair(); err != nil {
		t.Fatal(err)
	}
	c, err := config.New()
	if err != nil {
		t.Fatal(err)
	}
	c.ER.Skip = true

	buf := new(bytes.Buffer)
	if err := New(c).OutputTable(buf, tbl); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	var header, dataRow string
	for _, ln := range strings.Split(out, "\n") {
		l := strings.TrimSpace(ln)
		if strings.HasPrefix(l, "|") && strings.Contains(l, "Nullable") {
			header = l
		}
		if strings.HasPrefix(l, "| status ") {
			dataRow = l
		}
	}
	if header == "" || dataRow == "" {
		t.Fatalf("could not locate header/data row in output:\n%s", out)
	}

	hc := countGFMCells(header)
	dc := countGFMCells(dataRow)
	if hc != dc {
		t.Errorf("GFM cell-count mismatch: header=%d data=%d (a raw '|' splits the cell)\nheader:  %s\ndataRow: %s", hc, dc, header, dataRow)
	}
}

func TestOutputTablePipeInDefinitionRows(t *testing.T) {
	tbl := &schema.Table{
		Name: "users",
		Columns: []*schema.Column{
			{Name: "first_name", Type: "text"},
			{Name: "last_name", Type: "text"},
		},
		Constraints: []*schema.Constraint{
			{
				Name:    "users_full_name_check",
				Type:    "CHECK",
				Def:     "CHECK (((first_name || last_name) <> ''::text))",
				Comment: "concat | compare",
			},
		},
		Indexes: []*schema.Index{
			{
				Name:    "users_full_name_idx",
				Def:     "CREATE INDEX users_full_name_idx ON users (lower(first_name || ' ' || last_name))",
				Comment: "concat | lookup",
			},
		},
		Triggers: []*schema.Trigger{
			{
				Name:    "users_full_name_trg",
				Def:     "CREATE TRIGGER users_full_name_trg BEFORE INSERT ON users FOR EACH ROW WHEN ((NEW.first_name || NEW.last_name) <> ''::text) EXECUTE FUNCTION set_full_name()",
				Comment: "concat | guard",
			},
		},
	}
	s := &schema.Schema{Name: "s", Tables: []*schema.Table{tbl}}
	if err := s.Repair(); err != nil {
		t.Fatal(err)
	}
	c, err := config.New()
	if err != nil {
		t.Fatal(err)
	}
	c.ER.Skip = true

	buf := new(bytes.Buffer)
	if err := New(c).OutputTable(buf, tbl); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	tests := []struct {
		section string
		header  string
		prefix  string
		want    string
	}{
		{
			section: "constraint",
			header:  "| Name | Type | Definition | Comment |",
			prefix:  "| users_full_name_check ",
			want:    `| users_full_name_check | CHECK | CHECK (((first_name \|\| last_name) \<\> ''::text)) | concat \| compare |`,
		},
		{
			section: "index",
			header:  "| Name | Definition | Comment |",
			prefix:  "| users_full_name_idx ",
			want:    `| users_full_name_idx | CREATE INDEX users_full_name_idx ON users (lower(first_name \|\| ' ' \|\| last_name)) | concat \| lookup |`,
		},
		{
			section: "trigger",
			header:  "| Name | Definition | Comment |",
			prefix:  "| users_full_name_trg ",
			want:    `| users_full_name_trg | CREATE TRIGGER users_full_name_trg BEFORE INSERT ON users FOR EACH ROW WHEN ((NEW.first_name \|\| NEW.last_name) \<\> ''::text) EXECUTE FUNCTION set_full_name() | concat \| guard |`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.section, func(t *testing.T) {
			assertGFMRow(t, out, tt.header, tt.prefix, tt.want)
		})
	}
}

func TestOutputSchemaPipeInRows(t *testing.T) {
	s := &schema.Schema{
		Name: "s",
		Functions: []*schema.Function{
			{
				Name:       "public.concat_default",
				ReturnType: "text",
				Arguments:  "input text DEFAULT 'x' || 'y'",
				Type:       "FUNCTION",
			},
		},
		Enums: []*schema.Enum{
			{Name: "public.permission", Values: []string{"read|write", "execute"}},
		},
	}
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

	tests := []struct {
		section string
		header  string
		prefix  string
		want    string
	}{
		{
			section: "function",
			header:  "| Name | ReturnType | Arguments | Type |",
			prefix:  "| public.concat_default ",
			want:    `| public.concat_default | text | input text DEFAULT 'x' \|\| 'y' | FUNCTION |`,
		},
		{
			section: "enum",
			header:  "| Name | Values |",
			prefix:  "| public.permission ",
			want:    `| public.permission | read\|write, execute |`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.section, func(t *testing.T) {
			assertGFMRow(t, out, tt.header, tt.prefix, tt.want)
		})
	}
}
