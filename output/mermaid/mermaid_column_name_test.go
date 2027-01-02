package mermaid

import (
	"bytes"
	"io"
	"slices"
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
		{"", "_"},
		{"\u3000a", "_a"},
		{"\u3000", "_"},
		{"\u30002a", "_2a"},
		{"\u3000pk", "_pk"},
		{"\u00a0a", "_a"},
		{"\u2003a", "_a"},
		{"\u2028a", "_a"},
		{"\ufeffa", "_a"},
		{"a\u3000b", "a\u3000b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// a column without a type, which SQLite allows, needs a placeholder
			assertOutputLines(t, "t", []*schema.Column{{Name: tt.name, Type: "text"}, {Name: "untyped"}}, "",
				[]string{"  text " + tt.want, "  _ untyped"})
		})
	}
}

func TestOutputColumnTypes(t *testing.T) {
	tests := []struct {
		typ  string
		want string
	}{
		{"text", "text"},
		{"varchar(255)", "varchar_255_"},
		{"pk_type", "pk_type"},
		{"", "_"},
		{"2d_point", "_2d_point"},
		{"-x", "_-x"},
		{"pk", "_pk"},
		{"fk", "_fk"},
		{"UK", "_UK"},
		{"pk-a", "_pk-a"},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			assertOutputLines(t, "t", []*schema.Column{{Name: "id", Type: tt.typ}}, "", []string{"  " + tt.want + " id"})
		})
	}
}

func TestOutputTableNames(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"public.users", "public.users"},
		{"order items", "order items"},
		{"商品", "商品"},
		{"a_b", "a_b"},
		{"a%b", "a#37;b"},
		{"100%", "100#37;"},
		{`a\b`, "a#92;b"},
		{`a"b`, "a#34;b"},
		{"a\nb", "a#10;b"},
		// "#" is escaped so that these do not end up as the same name as "a%b"
		{"a#37;b", "a#35;37;b"},
		{"a#b", "a#35;b"},
		// ":" is kept unless the name gets an entity code
		{"style:a", "style:a"},
		{"db:100%", "db#58;100#37;"},
		{"style:a%b", "style#58;a#37;b"},
		// the characters of the placeholders Mermaid uses, which would end up as the same name as "a%"
		{"aﬂ°°37¶ß", "a#64258;°°37#182;ß"},
		// read as a direction statement
		{"direction TB", "direction#32;TB"},
		{"direction BT", "direction#32;BT"},
		{"direction RL", "direction#32;RL"},
		{"xdirection  lr_x", "xdirection#32; lr_x"},
		{"direction\tTB", "direction#9;TB"},
		{"direction\u3000TB", "direction#12288;TB"},
		{"style:direction TB", "style#58;direction#32;TB"},
		{"direction TD", "direction TD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertOutputLines(t, tt.name, []*schema.Column{{Name: "id", Type: "text"}}, "", []string{
				`"` + tt.want + `" {`,
				`"child" }o--|| "` + tt.want + `" : ""`,
				`"` + tt.want + `" }o--|| "child" : ""`,
			})
		})
	}
}

// A definition can contain a table name, and Mermaid drops the whole relation if it reads a direction statement there.
// Its preprocessing of "style" lines can also break the entity codes in a definition that has ":".
func TestOutputRelationDefinitions(t *testing.T) {
	tests := []struct {
		name      string
		tableName string
		def       string
		wantTable string
		wantDef   string
	}{
		{
			"direction statement", "direction TB", `REFERENCES "direction TB" (id)`,
			"direction#32;TB", "REFERENCES #quot;direction#32;TB#quot; (id)",
		},
		{
			"style and direction", "style:direction TB", `REFERENCES "style:direction TB"(id)`,
			"style#58;direction#32;TB", "REFERENCES #quot;style#58;direction#32;TB#quot;(id)",
		},
		{
			"style and double quotes", "style:a", `REFERENCES "style:a"(id)`,
			"style:a", "REFERENCES #quot;style#58;a#quot;(id)",
		},
		{
			"colon without an entity code", "t", "REFERENCES style:a(id)",
			"t", "REFERENCES style:a(id)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertOutputLines(t, tt.tableName, []*schema.Column{{Name: "id", Type: "text"}}, tt.def, []string{
				`"child" }o--|| "` + tt.wantTable + `" : "` + tt.wantDef + `"`,
			})
		})
	}
}

// assertOutputLines checks that every template block that prints the table contains the whole lines.
func assertOutputLines(t *testing.T, tableName string, columns []*schema.Column, def string, wants []string) {
	t.Helper()
	target := &schema.Table{Name: tableName, Columns: columns}
	child := &schema.Table{Name: "child", Columns: []*schema.Column{{Name: "t_id", Type: "text"}}}
	s := &schema.Schema{Name: "s", Tables: []*schema.Table{target, child}, Relations: []*schema.Relation{
		{
			Table: child, Columns: child.Columns, Cardinality: schema.ZeroOrMore,
			ParentTable: target, ParentColumns: columns[:1], ParentCardinality: schema.ExactlyOne, Def: def,
		},
		{
			Table: target, Columns: columns[:1], Cardinality: schema.ZeroOrMore,
			ParentTable: child, ParentColumns: child.Columns, ParentCardinality: schema.ExactlyOne,
		},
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
		"table":   func(wr io.Writer) error { return o.OutputTable(wr, target) },
		"related": func(wr io.Writer) error { return o.OutputTable(wr, child) },
	} {
		got := &bytes.Buffer{}
		if err := output(got); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(got.String(), "\n")
		for _, want := range wants {
			if !slices.Contains(lines, want) {
				t.Errorf("%s output does not contain the line %q:\n%s", label, want, got.String())
			}
		}
	}
}
