package config

import (
	"testing"

	"github.com/k1LoW/tbls/schema"
)

func TestModifySchemaChildCardinality(t *testing.T) {
	for _, tt := range []struct {
		name       string
		driver     string
		constraint schema.Constraint
		want       schema.Cardinality
	}{
		{"unique_subset", "", schema.Constraint{Type: "UNIQUE", Def: "UNIQUE (a)", Columns: []string{"a"}}, schema.ZeroOrOne},
		{"primary_key_subset", "", schema.Constraint{Type: "PRIMARY KEY", Def: "PRIMARY KEY (b)", Columns: []string{"b"}}, schema.ZeroOrOne},
		{"postgres_primary_key_subset", "postgres", schema.Constraint{Type: "PRIMARY KEY", Def: "PRIMARY KEY (b)", Columns: []string{"b"}}, schema.ZeroOrOne},
		{"clickhouse_primary_key_subset", "clickhouse", schema.Constraint{Type: "PRIMARY KEY", Def: "PRIMARY KEY (b)", Columns: []string{"b"}}, schema.ZeroOrMore},
		{"clickhouse_unique_subset", "clickhouse", schema.Constraint{Type: "UNIQUE", Def: "UNIQUE (a)", Columns: []string{"a"}}, schema.ZeroOrOne},
		{"full_primary_key", "", schema.Constraint{Type: "PRIMARY KEY", Def: "PRIMARY KEY (a, b)", Columns: []string{"a", "b"}}, schema.ZeroOrOne},
		{"clickhouse_full_primary_key", "clickhouse", schema.Constraint{Type: "PRIMARY KEY", Def: "PRIMARY KEY (a, b)", Columns: []string{"a", "b"}}, schema.ZeroOrMore},
		{"clickhouse_sorting_key", "clickhouse", schema.Constraint{Type: "SORTING KEY", Def: "ORDER BY (a, b)", Columns: []string{"a", "b"}}, schema.ZeroOrMore},
		{"reordered_key", "", schema.Constraint{Type: "UNIQUE", Def: "UNIQUE (b, a)", Columns: []string{"b", "a"}}, schema.ZeroOrOne},
		{"definition_only_full_key", "", schema.Constraint{Def: "UNIQUE (a, b)", Columns: []string{"a", "b"}}, schema.ZeroOrOne},
		{"partly_overlapping_key", "", schema.Constraint{Type: "UNIQUE", Def: "UNIQUE (a, c)", Columns: []string{"a", "c"}}, schema.ZeroOrMore},
		{"superset", "", schema.Constraint{Type: "UNIQUE", Def: "UNIQUE (a, b, c)", Columns: []string{"a", "b", "c"}}, schema.ZeroOrMore},
		{"empty_key", "", schema.Constraint{Type: "UNIQUE", Def: "UNIQUE"}, schema.ZeroOrMore},
		{"check_subset", "", schema.Constraint{Type: "CHECK", Def: "CHECK (a <> 'unique')", Columns: []string{"a"}}, schema.ZeroOrMore},
		{"check_full", "", schema.Constraint{Type: "CHECK", Def: "CHECK (a <> b OR b = 'unique')", Columns: []string{"a", "b"}}, schema.ZeroOrMore},
		{"spanner_primary_key_subset", "spanner", schema.Constraint{Type: "PRIMARY_KEY", Def: "PRIMARY KEY(b)", Columns: []string{"b"}}, schema.ZeroOrOne},
		{"spanner_full_primary_key", "spanner", schema.Constraint{Type: "PRIMARY_KEY", Def: "PRIMARY KEY(a, b)", Columns: []string{"a", "b"}}, schema.ZeroOrOne},
		{"clickhouse_sorting_key_named_unique", "clickhouse", schema.Constraint{Type: "SORTING KEY", Def: "ORDER BY (unique_id, b)", Columns: []string{"a", "b"}}, schema.ZeroOrMore},
		{"foreign_key_named_unique", "sqlite", schema.Constraint{Type: schema.TypeFK, Def: "FOREIGN KEY (unique_id, b) REFERENCES parents (unique_id, b)", Columns: []string{"a", "b"}}, schema.ZeroOrMore},
		{"type_only_full_primary_key", "", schema.Constraint{Type: "PRIMARY KEY", Columns: []string{"a", "b"}}, schema.ZeroOrOne},
		{"type_only_primary_key_subset", "", schema.Constraint{Type: "PRIMARY KEY", Columns: []string{"a"}}, schema.ZeroOrOne},
		{"definition_only_subset", "", schema.Constraint{Def: "UNIQUE (a)", Columns: []string{"a"}}, schema.ZeroOrOne},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := parentCardinalitySchema([]bool{false, true}, "parents", "FOREIGN KEY (a, b) REFERENCES parents(a, b)")
			if tt.driver != "" {
				s.Driver = &schema.Driver{Name: tt.driver}
			}
			child := s.Relations[0].Table
			child.Columns = append(child.Columns, &schema.Column{Name: "c", Type: "integer"})
			child.Constraints = []*schema.Constraint{&tt.constraint}
			c, err := New()
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ModifySchema(s); err != nil {
				t.Fatal(err)
			}
			if got := s.Relations[0].Cardinality; got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestModifySchemaParentCardinality(t *testing.T) {
	for _, tt := range []struct {
		name       string
		nullable   []bool
		def        string
		parentName string
		want       schema.Cardinality
	}{
		{"single_required", []bool{false}, "FOREIGN KEY (a) REFERENCES parents(a)", "parents", schema.ExactlyOne},
		{"single_nullable", []bool{true}, "FOREIGN KEY (a) REFERENCES parents(a)", "parents", schema.ZeroOrOne},
		{"simple_required", []bool{false, false}, "FOREIGN KEY (a, b) REFERENCES parents(a, b)", "parents", schema.ExactlyOne},
		{"simple_first_nullable", []bool{true, false}, "FOREIGN KEY (a, b) REFERENCES parents(a, b)", "parents", schema.ZeroOrOne},
		{"simple_second_nullable", []bool{false, true}, "FOREIGN KEY (a, b) REFERENCES parents(a, b)", "parents", schema.ZeroOrOne},
		{"simple_all_nullable", []bool{true, true}, "FOREIGN KEY (a, b) REFERENCES parents(a, b)", "parents", schema.ZeroOrOne},
		{"explicit_simple_mixed", []bool{true, false}, "FOREIGN KEY (a, b) REFERENCES parents(a, b) MATCH SIMPLE", "parents", schema.ZeroOrOne},
		{"full_required", []bool{false, false}, "FOREIGN KEY (a, b) REFERENCES parents(a, b) MATCH FULL", "parents", schema.ExactlyOne},
		{"full_first_nullable", []bool{true, false}, "FOREIGN KEY (a, b) REFERENCES parents(a, b) MATCH FULL", "parents", schema.ExactlyOne},
		{"full_second_nullable", []bool{false, true}, "FOREIGN KEY (a, b) REFERENCES parents(a, b) MATCH FULL", "parents", schema.ExactlyOne},
		{"full_all_nullable", []bool{true, true}, "FOREIGN KEY (a, b) REFERENCES parents(a, b) MATCH FULL", "parents", schema.ZeroOrOne},
		{"quoted_parent_name", []bool{true, false}, `FOREIGN KEY (a, b) REFERENCES "MATCH FULL"(a, b)`, "MATCH FULL", schema.ZeroOrOne},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := parentCardinalitySchema(tt.nullable, tt.parentName, tt.def)
			c, err := New()
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ModifySchema(s); err != nil {
				t.Fatal(err)
			}
			if got := s.Relations[0].ParentCardinality; got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestModifySchemaParentCardinalityOverride(t *testing.T) {
	s := parentCardinalitySchema([]bool{true, false}, "parents", "FOREIGN KEY (a, b) REFERENCES parents(a, b)")
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	c.Relations = []AdditionalRelation{{
		Table:             "children",
		Columns:           []string{"a", "b"},
		ParentTable:       "parents",
		ParentColumns:     []string{"a", "b"},
		ParentCardinality: "exactly one",
		Override:          true,
	}}
	if err := c.ModifySchema(s); err != nil {
		t.Fatal(err)
	}
	if got := s.Relations[0].ParentCardinality; got != schema.ExactlyOne {
		t.Errorf("got %s, want explicit override %s", got, schema.ExactlyOne)
	}
}

func parentCardinalitySchema(nullable []bool, parentName, def string) *schema.Schema {
	child := &schema.Table{Name: "children"}
	parent := &schema.Table{Name: parentName}
	for i, allowsNull := range nullable {
		name := string(rune('a' + i))
		child.Columns = append(child.Columns, &schema.Column{Name: name, Type: "integer", Nullable: allowsNull})
		parent.Columns = append(parent.Columns, &schema.Column{Name: name, Type: "integer"})
	}
	relation := &schema.Relation{
		Table:         child,
		Columns:       child.Columns,
		ParentTable:   parent,
		ParentColumns: parent.Columns,
		Def:           def,
	}
	return &schema.Schema{Tables: []*schema.Table{child, parent}, Relations: []*schema.Relation{relation}}
}
