package mermaid

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/k1LoW/tbls/config"
	"github.com/k1LoW/tbls/schema"
)

// A single attribute name that Mermaid cannot parse makes the whole ER diagram fail to render.
func TestOutputColumnNames(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"id", "id"},
		{"商品名", "商品名"},
		{"address.city", "address.city"},
		{"price(usd)", "price(usd)"},
		{"uk_code", "uk_code"},
		{"_id", "_id"},
		{"*a", "*a"},
		{"(old)", "_(old)"},
		{"a,b[0]", "a,b[0]"},
		{"latency_µs", "latency_µs"},
		{"unit price", "unit_price"},
		{"order#", "order_"},
		{"a/b", "a_b"},
		{"2fa_enabled", "_2fa_enabled"},
		{"-x", "_-x"},
		{"uk", "_uk"},
		{"PK", "_PK"},
		{"fk-id", "_fk-id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			col := &schema.Column{Name: tt.name, Type: "text"}
			// a column without a type, which SQLite allows, needs a placeholder
			parent := &schema.Table{Name: "t", Columns: []*schema.Column{col, {Name: "untyped"}}}
			child := &schema.Table{Name: "c", Columns: []*schema.Column{{Name: "t_id", Type: "text"}}}
			s := &schema.Schema{Name: "s", Tables: []*schema.Table{parent, child}, Relations: []*schema.Relation{
				{Table: child, Columns: child.Columns, ParentTable: parent, ParentColumns: []*schema.Column{col}},
			}}
			if err := s.Repair(); err != nil {
				t.Fatal(err)
			}
			c, err := config.New()
			if err != nil {
				t.Fatal(err)
			}
			if err := c.LoadConfigFile(""); err != nil {
				t.Fatal(err)
			}
			o := New(c)
			for label, output := range map[string]func(io.Writer) error{
				"schema":  func(wr io.Writer) error { return o.OutputSchema(wr, s) },
				"table":   func(wr io.Writer) error { return o.OutputTable(wr, parent) },
				"related": func(wr io.Writer) error { return o.OutputTable(wr, child) },
			} {
				got := &bytes.Buffer{}
				if err := output(got); err != nil {
					t.Fatal(err)
				}
				for _, want := range []string{"\n  text " + tt.want, "\n  _ untyped\n"} {
					if !strings.Contains(got.String(), want) {
						t.Errorf("%s output does not contain %q:\n%s", label, want, got.String())
					}
				}
			}
		})
	}
}
