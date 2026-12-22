package schema

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestNormalizeTableName(t *testing.T) {
	tests := []struct {
		s    *Schema
		name string
		want string
	}{
		{&Schema{}, "testtable", "testtable"},
		{&Schema{Driver: &Driver{Name: "postgres", Meta: &DriverMeta{CurrentSchema: "public"}}}, "testtable", "public.testtable"},
		{&Schema{Driver: &Driver{Name: "mysql", Meta: &DriverMeta{CurrentSchema: "public"}}}, "testtable", "testtable"},
		{&Schema{Driver: &Driver{Name: "postgres", Meta: &DriverMeta{CurrentSchema: ""}}}, "testtable", "testtable"},
		{&Schema{Driver: &Driver{Name: "postgres", Meta: &DriverMeta{CurrentSchema: "public"}}}, "other.testtable", "other.testtable"},
	}
	for i, tt := range tests {
		t.Run(fmt.Sprintf("%d", i), func(t *testing.T) {
			got := tt.s.NormalizeTableName(tt.name)
			if got != tt.want {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestSchema_FindTableByName(t *testing.T) {
	schema := Schema{
		Name: "testschema",
		Tables: []*Table{
			&Table{
				Name:    "a",
				Comment: "table a",
			},
			&Table{
				Name:    "b",
				Comment: "table b",
			},
		},
	}
	table, _ := schema.FindTableByName("b")
	want := "table b"
	got := table.Comment
	if got != want {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestTable_FindColumnByName(t *testing.T) {
	table := Table{
		Name: "testtable",
		Columns: []*Column{
			&Column{
				Name:    "a",
				Comment: "column a",
			},
			&Column{
				Name:    "b",
				Comment: "column b",
			},
		},
	}
	column, _ := table.FindColumnByName("b")
	want := "column b"
	got := column.Comment
	if got != want {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestTable_FindConstrainsByColumnName(t *testing.T) {
	table := Table{
		Name: "testtable",
		Columns: []*Column{
			&Column{
				Name:    "a",
				Comment: "column a",
			},
			&Column{
				Name:    "b",
				Comment: "column b",
			},
		},
	}
	table.Constraints = []*Constraint{
		&Constraint{
			Name:              "PRIMARY",
			Type:              "PRIMARY KEY",
			Def:               "PRIMARY KEY(a)",
			ReferencedTable:   nil,
			Table:             &table.Name,
			Columns:           []string{"a"},
			ReferencedColumns: []string{},
		},
		&Constraint{
			Name:              "UNIQUE",
			Type:              "UNIQUE",
			Def:               "UNIQUE KEY a (b)",
			ReferencedTable:   nil,
			Table:             &table.Name,
			Columns:           []string{"b"},
			ReferencedColumns: []string{},
		},
	}

	got := table.FindConstrainsByColumnName("a")
	if want := 1; len(got) != want {
		t.Errorf("got %v\nwant %v", len(got), want)
	}
	if want := "PRIMARY"; got[0].Name != want {
		t.Errorf("got %v\nwant %v", got[0].Name, want)
	}
}

func TestTable_hasColumnWithValues(t *testing.T) {
	tests := []struct {
		testName  string
		name      string
		addColumn *Column
		want      bool
	}{
		{"Has no ExtraDef value.", ColumnExtraDef, &Column{Name: "b"}, false},
		{"Has ExtraDef value", ColumnExtraDef, &Column{Name: "b", ExtraDef: "ExtraDef"}, true},
		{"Occurrences is invalid", ColumnOccurrences, &Column{Name: "b", Occurrences: sql.NullInt32{Valid: false}}, false},
		{"Occurrences is valid", ColumnOccurrences, &Column{Name: "b", Occurrences: sql.NullInt32{Valid: true}}, true},
		{"Percents is invalid", ColumnPercents, &Column{Name: "b", Percents: sql.NullFloat64{Valid: false}}, false},
		{"Percents is valid", ColumnPercents, &Column{Name: "b", Percents: sql.NullFloat64{Valid: true}}, true},
		{"Has no ChildRelations", ColumnChildren, &Column{Name: "b"}, false},
		{"Has ChildRelations", ColumnChildren, &Column{Name: "b", ChildRelations: []*Relation{{}}}, true},
		{"Has no ParentRelations", ColumnParents, &Column{Name: "b"}, false},
		{"Has ParentRelations", ColumnParents, &Column{Name: "b", ParentRelations: []*Relation{{}}}, true},
		{"Has no Comment", ColumnComment, &Column{Name: "b"}, false},
		{"Has Comment", ColumnComment, &Column{Name: "b", Comment: "comment"}, true},
		{"Has no Labels", ColumnLabels, &Column{Name: "b"}, false},
		{"Has Labels", ColumnLabels, &Column{Name: "b", Labels: Labels{{Name: "TestLabel"}}}, true},
	}

	for _, tt := range tests {
		t.Run(tt.testName, func(t *testing.T) {
			table := Table{
				Name: "testTable",
				Columns: []*Column{
					&Column{
						Name: "a",
					},
				},
			}
			table.Columns = append(table.Columns, tt.addColumn)

			got := table.hasColumnWithValues(tt.name)
			if got != tt.want {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestTable_ShowColumn(t *testing.T) {
	tests := []struct {
		testName    string
		table       Table
		name        string
		hideColumns []string
		want        bool
	}{
		{"No hideColumns", Table{Name: "testTable"}, ColumnComment, []string{}, true},
		{"hideColumns without value", Table{Name: "testTable"}, ColumnComment, []string{ColumnComment}, false},
		{"hideColumns with value", Table{Name: "testTable", Columns: []*Column{{Name: "testColumn", Comment: "comment"}}}, ColumnComment, []string{ColumnComment}, true},
	}

	for _, tt := range tests {
		t.Run(tt.testName, func(t *testing.T) {
			got := tt.table.ShowColumn(tt.name, tt.hideColumns)
			if got != tt.want {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestSchema_Sort(t *testing.T) {
	schema := Schema{
		Name: "testschema",
		Tables: []*Table{
			&Table{
				Name:    "b",
				Comment: "table b",
			},
			&Table{
				Name:    "a",
				Comment: "table a",
				Columns: []*Column{
					&Column{
						Name:    "b",
						Comment: "column b",
					},
					&Column{
						Name:    "a",
						Comment: "column a",
					},
				},
			},
		},
		Functions: []*Function{
			&Function{
				Name:      "b",
				Arguments: "arg b",
			},
			&Function{
				Name:      "b",
				Arguments: "arg a",
			},
		},
	}
	if err := schema.Sort(); err != nil {
		t.Error(err)
	}
	want := "a"
	got := schema.Tables[0].Name
	if got != want {
		t.Errorf("got %v\nwant %v", got, want)
	}
	want2 := "a"
	got2 := schema.Tables[0].Columns[0].Name
	if got2 != want2 {
		t.Errorf("got %v\nwant %v", got2, want2)
	}
	want3 := "arg a"
	got3 := schema.Functions[0].Arguments
	if got3 != want3 {
		t.Errorf("got %v\nwant %v", got3, want3)
	}
}

func TestSchema_SortParentRelationsByParentTable(t *testing.T) {
	// format.sort must order the Parents column by the referenced parent
	// table name. Relation.Table is the child; sorting on it is a no-op
	// when every relation on a column shares the same child table (#876).
	child := &Table{Name: "child"}
	parentB := &Table{Name: "b"}
	parentA := &Table{Name: "a"}
	col := &Column{Name: "fk"}
	child.Columns = []*Column{col}
	relB := &Relation{Table: child, ParentTable: parentB, Columns: []*Column{col}, ParentColumns: []*Column{}}
	relA := &Relation{Table: child, ParentTable: parentA, Columns: []*Column{col}, ParentColumns: []*Column{}}
	// Intentionally out of name order (b before a), as OID/creation order often is.
	col.ParentRelations = []*Relation{relB, relA}

	s := &Schema{Name: "test", Tables: []*Table{child, parentB, parentA}, Relations: []*Relation{relB, relA}}
	if err := s.Sort(); err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(col.ParentRelations))
	for i, r := range col.ParentRelations {
		got[i] = r.ParentTable.Name
	}
	want := []string{"a", "b"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ParentRelations order (-want +got):\n%s", diff)
	}
}

func TestSchema_SortRelationsOfSameChildTable(t *testing.T) {
	child := &Table{Name: "child"}
	parentA := &Table{Name: "a"}
	parentB := &Table{Name: "b"}
	x, y := &Column{Name: "x"}, &Column{Name: "y"}
	id, code := &Column{Name: "id"}, &Column{Name: "code"}
	child.Columns = []*Column{x, y}
	parentA.Columns = []*Column{id, code}
	parentB.Columns = []*Column{id}

	toB := &Relation{Table: child, Columns: []*Column{x}, ParentTable: parentB, ParentColumns: []*Column{id}}
	yToA := &Relation{Table: child, Columns: []*Column{y}, ParentTable: parentA, ParentColumns: []*Column{id}}
	xToAID := &Relation{Table: child, Columns: []*Column{x}, ParentTable: parentA, ParentColumns: []*Column{id}}
	xToACode := &Relation{Table: child, Columns: []*Column{x}, ParentTable: parentA, ParentColumns: []*Column{code}}
	want := []*Relation{xToACode, xToAID, yToA, toB}

	for _, relations := range [][]*Relation{
		{toB, yToA, xToAID, xToACode},
		{xToAID, toB, xToACode, yToA},
	} {
		s := &Schema{Name: "test", Tables: []*Table{child, parentA, parentB}, Relations: relations}
		if err := s.Sort(); err != nil {
			t.Fatal(err)
		}
		for i, r := range s.Relations {
			if r != want[i] {
				t.Errorf("relations[%d]: got %s(%s) -> %s(%s)", i, r.Table.Name, r.Columns[0].Name, r.ParentTable.Name, r.ParentColumns[0].Name)
			}
		}
	}
}

func TestSchema_SortEnums(t *testing.T) {
	s := &Schema{
		Name: "test",
		Enums: []*Enum{
			{Name: "public.status", Values: []string{"pending", "paid", "shipped"}},
			{Name: "public.kind", Values: []string{"b", "a"}},
		},
	}
	if err := s.Sort(); err != nil {
		t.Fatal(err)
	}
	want := []*Enum{
		{Name: "public.kind", Values: []string{"b", "a"}},
		{Name: "public.status", Values: []string{"pending", "paid", "shipped"}},
	}
	if diff := cmp.Diff(s.Enums, want); diff != "" {
		t.Error(diff)
	}
}

func TestRepair(t *testing.T) {
	got := &Schema{}
	f, err := os.Open(filepath.Join(testdataDir(), "test_repair.golden"))
	if err != nil {
		t.Error(err)
	}
	dec := json.NewDecoder(f)
	if err := dec.Decode(got); err != nil {
		t.Error(err)
	}
	if err := got.Repair(); err != nil {
		t.Error(err)
	}

	want := newTestSchema(t)

	if diff := cmp.Diff(got, want, nil); diff != "" {
		t.Errorf("%s", diff)
	}

	b, err := json.Marshal(want)
	if err != nil {
		t.Error(err)
	}
	want2 := &Schema{}
	if err := json.Unmarshal(b, want2); err != nil {
		t.Error(err)
	}
	if err := want2.Repair(); err != nil {
		t.Error(err)
	}
	if diff := cmp.Diff(want, want2, nil); diff != "" {
		t.Errorf("%s", diff)
	}
}

func TestIndexMarshalJSONColumns(t *testing.T) {
	// An expression index has no column names; columns must still be an array.
	table := "t"
	b, err := json.Marshal(&Index{Name: "idx", Def: "CREATE INDEX idx ON t (lower(name))", Table: &table})
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	want := `{"name":"idx","def":"CREATE INDEX idx ON t (lower(name))","table":"t","columns":[]}`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestClone(t *testing.T) {
	want := newTestSchema(t)
	got, err := want.Clone()
	if err != nil {
		t.Error(err)
	}
	if diff := cmp.Diff(got, want, nil); diff != "" {
		t.Errorf("%s", diff)
	}
}

func testdataDir() string {
	wd, _ := os.Getwd()
	dir, _ := filepath.Abs(filepath.Join(filepath.Dir(wd), "testdata"))
	return dir
}

func newTestSchema(t *testing.T) *Schema {
	t.Helper()
	ca := &Column{
		Name:     "a",
		Type:     "bigint(20)",
		Comment:  "column a",
		Nullable: false,
	}
	cb := &Column{
		Name:     "b",
		Type:     "text",
		Comment:  "column b",
		Nullable: true,
	}

	ta := &Table{
		Name:    "a",
		Type:    "BASE TABLE",
		Comment: "table a",
		Columns: []*Column{
			ca,
			&Column{
				Name:     "a2",
				Type:     "datetime",
				Comment:  "column a2",
				Nullable: false,
				Default: sql.NullString{
					String: "CURRENT_TIMESTAMP",
					Valid:  true,
				},
			},
		},
	}

	tb := &Table{
		Name:    "b",
		Type:    "BASE TABLE",
		Comment: "table b",
		Columns: []*Column{
			cb,
			&Column{
				Name:     "b2",
				Comment:  "column b2",
				Type:     "text",
				Nullable: true,
			},
		},
	}
	r := &Relation{
		Table:         ta,
		Columns:       []*Column{ca},
		ParentTable:   tb,
		ParentColumns: []*Column{cb},
	}
	ca.ParentRelations = []*Relation{r}
	cb.ChildRelations = []*Relation{r}

	s := &Schema{
		Name: "testschema",
		Tables: []*Table{
			ta,
			tb,
		},
		Relations: []*Relation{
			r,
		},
		Driver: &Driver{
			Name:            "testdriver",
			DatabaseVersion: "1.0.0",
			Meta:            &DriverMeta{},
		},
	}
	return s
}

func TestViewpointsMerge(t *testing.T) {
	t.Run("same tables with different names should not be merged", func(t *testing.T) {
		vs := Viewpoints{}

		v1 := &Viewpoint{
			Name:   "Viewpoint 1",
			Tables: []string{"table_a", "table_b"},
		}
		v2 := &Viewpoint{
			Name:   "Viewpoint 2",
			Tables: []string{"table_a", "table_b"},
		}

		vs = vs.Merge(v1)
		vs = vs.Merge(v2)

		if len(vs) != 2 {
			t.Fatalf("expected 2 viewpoints, got %d", len(vs))
		}
		if vs[0].Name != "Viewpoint 1" {
			t.Errorf("expected first viewpoint name to be 'Viewpoint 1', got '%s'", vs[0].Name)
		}
		if vs[1].Name != "Viewpoint 2" {
			t.Errorf("expected second viewpoint name to be 'Viewpoint 2', got '%s'", vs[1].Name)
		}
	})

	t.Run("same labels with different names should not be merged", func(t *testing.T) {
		vs := Viewpoints{}

		v1 := &Viewpoint{
			Name:   "Label Viewpoint 1",
			Labels: []string{"label1", "label2"},
		}
		v2 := &Viewpoint{
			Name:   "Label Viewpoint 2",
			Labels: []string{"label1", "label2"},
		}

		vs = vs.Merge(v1)
		vs = vs.Merge(v2)

		if len(vs) != 2 {
			t.Fatalf("expected 2 viewpoints, got %d", len(vs))
		}
		if vs[0].Name != "Label Viewpoint 1" {
			t.Errorf("expected first viewpoint name to be 'Label Viewpoint 1', got '%s'", vs[0].Name)
		}
		if vs[1].Name != "Label Viewpoint 2" {
			t.Errorf("expected second viewpoint name to be 'Label Viewpoint 2', got '%s'", vs[1].Name)
		}
	})

	t.Run("same name should be merged (updated)", func(t *testing.T) {
		vs := Viewpoints{}

		v1 := &Viewpoint{
			Name:   "Same Name",
			Tables: []string{"table_a"},
			Desc:   "First description",
		}
		v2 := &Viewpoint{
			Name:   "Same Name",
			Tables: []string{"table_b"},
			Desc:   "Updated description",
		}

		vs = vs.Merge(v1)
		vs = vs.Merge(v2)

		if len(vs) != 1 {
			t.Errorf("expected 1 viewpoint, got %d", len(vs))
		}
		if vs[0].Desc != "Updated description" {
			t.Errorf("expected viewpoint to be updated, got desc '%s'", vs[0].Desc)
		}
	})

	t.Run("different names and different tables should not be merged", func(t *testing.T) {
		vs := Viewpoints{}

		v1 := &Viewpoint{
			Name:   "Viewpoint A",
			Tables: []string{"table_a"},
		}
		v2 := &Viewpoint{
			Name:   "Viewpoint B",
			Tables: []string{"table_b"},
		}

		vs = vs.Merge(v1)
		vs = vs.Merge(v2)

		if len(vs) != 2 {
			t.Errorf("expected 2 viewpoints, got %d", len(vs))
		}
	})
}

func TestViewpointName(t *testing.T) {
	tests := []struct {
		id    string
		index int
		want  string
	}{
		{"", 0, "viewpoint-0"},
		{"", 3, "viewpoint-3"},
		{"overview", 0, "viewpoint-overview"},
		{"概要", 1, "viewpoint-概要"},
		{"../../pwned", 2, "viewpoint-2"}, // path separators fall back to index
		{`a\b`, 4, "viewpoint-4"},         // backslash falls back to index
	}
	for _, tt := range tests {
		if got := ViewpointName(tt.id, tt.index); got != tt.want {
			t.Errorf("ViewpointName(%q, %d) = %q, want %q", tt.id, tt.index, got, tt.want)
		}
	}
}

func TestFindViewpoint(t *testing.T) {
	s := &Schema{
		Viewpoints: Viewpoints{
			&Viewpoint{ID: "overview", Name: "Overview"},
			&Viewpoint{Name: "No ID"},
		},
	}
	tests := []struct {
		locator   string
		wantErr   bool
		want      string
		wantIndex int
	}{
		{"overview", false, "Overview", 0}, // by id
		{"0", false, "Overview", 0},         // by index
		{"1", false, "No ID", 1},            // by index
		{"unknown", true, "", 0},            // unknown id and not a number
		{"2", true, "", 0},                  // index out of range
		{"-1", true, "", 0},                 // negative index
	}
	for _, tt := range tests {
		v, index, err := s.FindViewpoint(tt.locator)
		if tt.wantErr {
			if err == nil {
				t.Errorf("FindViewpoint(%q) expected error, got nil", tt.locator)
			}
			continue
		}
		if err != nil {
			t.Errorf("FindViewpoint(%q) unexpected error: %v", tt.locator, err)
			continue
		}
		if v.Name != tt.want {
			t.Errorf("FindViewpoint(%q) = %q, want %q", tt.locator, v.Name, tt.want)
		}
		if index != tt.wantIndex {
			t.Errorf("FindViewpoint(%q) index = %d, want %d", tt.locator, index, tt.wantIndex)
		}
	}
}

func TestSchema_HasFunctionWithComment(t *testing.T) {
	tests := []struct {
		name      string
		functions []*Function
		want      bool
	}{
		{"no functions", nil, false},
		{"no comments", []*Function{{Name: "a"}, {Name: "b"}}, false},
		{"one comment", []*Function{{Name: "a"}, {Name: "b", Comment: "comment"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Schema{Functions: tt.functions}
			if got := s.HasFunctionWithComment(); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
