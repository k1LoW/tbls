//go:build postgres

package postgres

import (
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	_ "github.com/k1LoW/tbls/internal/dburlscheme"
	"github.com/k1LoW/tbls/schema"
	_ "github.com/lib/pq"
	"github.com/xo/dburl"
)

var s *schema.Schema
var db *sql.DB

func TestMain(m *testing.M) {
	s = &schema.Schema{
		Name: "testdb",
	}
	db, _ = dburl.Open("pg://postgres:pgpass@localhost:55413/testdb?sslmode=disable")
	defer db.Close()
	exit := m.Run()
	if exit != 0 {
		os.Exit(exit)
	}
}

func TestAnalyzeView(t *testing.T) {
	driver := New(db)
	err := driver.Analyze(s)
	if err != nil {
		t.Errorf("%+v", err)
	}
	view, _ := s.FindTableByName("post_comments")
	want := view.Def
	if want == "" {
		t.Errorf("got not empty string.")
	}
}

func TestExtraDef(t *testing.T) {
	driver := New(db)
	if err := driver.Analyze(s); err != nil {
		t.Fatal(err)
	}
	tbl, _ := s.FindTableByName("comments")
	{
		c, _ := tbl.FindColumnByName("post_id_desc")
		got := c.ExtraDef
		if want := "GENERATED ALWAYS AS (post_id * '-1'::integer) STORED"; got != want {
			t.Errorf("got %v\nwant %v", got, want)
		}
	}
}

func TestInfo(t *testing.T) {
	driver := New(db)
	d, err := driver.Info()
	if err != nil {
		t.Errorf("%v", err)
	}
	if d.Name != "postgres" {
		t.Errorf("got %v\nwant %v", d.Name, "postgres")
	}
	if d.DatabaseVersion == "" {
		t.Errorf("got not empty string.")
	}
}

func TestTriggersOrder(t *testing.T) {
	if _, err := db.Exec(`DROP TABLE IF EXISTS tbls_trigger_order`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE tbls_trigger_order (a int)`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = db.Exec(`DROP TABLE IF EXISTS tbls_trigger_order`)
	}()
	// Create the triggers in descending name order so that creation order and name order differ.
	if _, err := db.Exec(`CREATE TRIGGER trg_tbls_trigger_order_b AFTER INSERT ON tbls_trigger_order FOR EACH ROW EXECUTE PROCEDURE update_updated()`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER trg_tbls_trigger_order_a AFTER INSERT ON tbls_trigger_order FOR EACH ROW EXECUTE PROCEDURE update_updated()`); err != nil {
		t.Fatal(err)
	}

	driver := New(db)
	sc := &schema.Schema{Name: "testdb"}
	if err := driver.Analyze(sc); err != nil {
		t.Fatal(err)
	}

	tbl, err := sc.FindTableByName("public.tbls_trigger_order")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, trig := range tbl.Triggers {
		got = append(got, trig.Name)
	}
	want := []string{"trg_tbls_trigger_order_b", "trg_tbls_trigger_order_a"}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestEnumsOrder(t *testing.T) {
	if _, err := db.Exec(`DROP TYPE IF EXISTS tbls_enum_order`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TYPE tbls_enum_order AS ENUM ('pending', 'shipped')`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = db.Exec(`DROP TYPE IF EXISTS tbls_enum_order`)
	}()
	// Add a value in the middle so that the order of the rows in pg_enum and the definition order differ.
	if _, err := db.Exec(`ALTER TYPE tbls_enum_order ADD VALUE 'paid' BEFORE 'shipped'`); err != nil {
		t.Fatal(err)
	}

	driver := New(db)
	sc := &schema.Schema{Name: "testdb"}
	if err := driver.Analyze(sc); err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, e := range sc.Enums {
		if e.Name == "public.tbls_enum_order" {
			got = e.Values
		}
	}
	want := []string{"pending", "paid", "shipped"}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestEnumTypesOrder(t *testing.T) {
	const drop = `DROP TYPE IF EXISTS tbls_enum_type_order_c, tbls_enum_type_order_b, tbls_enum_type_order_a`
	if _, err := db.Exec(drop); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = db.Exec(drop)
	}()
	// Created in reverse name order so that the creation order and the name order differ.
	for _, q := range []string{
		`CREATE TYPE tbls_enum_type_order_c AS ENUM ('one', 'two')`,
		`CREATE TYPE tbls_enum_type_order_b AS ENUM ('one', 'two')`,
		`CREATE TYPE tbls_enum_type_order_a AS ENUM ('one', 'two')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	driver := New(db)
	sc := &schema.Schema{Name: "testdb"}
	if err := driver.Analyze(sc); err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, e := range sc.Enums {
		if strings.HasPrefix(e.Name, "public.tbls_enum_type_order_") {
			got = append(got, e.Name)
		}
	}
	want := []string{"public.tbls_enum_type_order_c", "public.tbls_enum_type_order_b", "public.tbls_enum_type_order_a"}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
}

func TestParseFK(t *testing.T) {
	tests := []struct {
		in              string
		wantCols        []string
		wantParentTable string
		wantParentCols  []string
	}{
		{"FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE", []string{"user_id"}, "users", []string{"id"}},
		{"FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL (user_id)", []string{"user_id"}, "users", []string{"id"}},
		{"FOREIGN KEY (room_id, PERIOD during) REFERENCES room(id, PERIOD during)", []string{"room_id", "during"}, "room", []string{"id", "during"}},
		{`FOREIGN KEY ("PERIOD id") REFERENCES parent("PERIOD id")`, []string{"PERIOD id"}, "parent", []string{"PERIOD id"}},
		{`FOREIGN KEY (room_id, PERIOD "PERIOD range") REFERENCES room(id, PERIOD "PERIOD range")`, []string{"room_id", "PERIOD range"}, "room", []string{"id", "PERIOD range"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			gotCols, gotParentTable, gotParentCols, err := parseFK(tt.in)
			if err != nil {
				t.Error(err)
				return
			}
			if diff := cmp.Diff(gotCols, tt.wantCols, nil); diff != "" {
				t.Error(diff)
			}
			if gotParentTable != tt.wantParentTable {
				t.Errorf("got %v want %v", gotParentTable, tt.wantParentTable)
			}
			if diff := cmp.Diff(gotParentCols, tt.wantParentCols, nil); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestAnalyzeConstraintReferencedTable(t *testing.T) {
	driver := New(db)
	if err := driver.Analyze(s); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		tableName      string
		constraintName string
		want           string
	}{
		{"user_options", "user_options_user_id_fk", "public.users"},
		{"backup.blog_options", "blog_options_blog_id_fk", "backup.blogs"},
		{"time.referencing", "referencing_bar_id", "time.bar"},
	}

	for _, tt := range tests {
		t.Run(tt.constraintName, func(t *testing.T) {
			table, err := s.FindTableByName(tt.tableName)
			if err != nil {
				t.Fatal(err)
			}
			constraint, err := table.FindConstraintByName(tt.constraintName)
			if err != nil {
				t.Fatal(err)
			}
			if constraint.ReferencedTable == nil {
				t.Fatalf("constraint %s has nil referenced table", tt.constraintName)
			}
			if got := *constraint.ReferencedTable; got != tt.want {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestAnalyzeForeignKeyWithQuotedIdentifiers(t *testing.T) {
	if _, err := db.Exec(`
		CREATE TABLE "tbls fk parent" (
			a int, "b, key" int, PRIMARY KEY ("b, key", a)
		);
		CREATE TABLE tbls_fk_child (
			"a""ref" int, b int,
			FOREIGN KEY (b, "a""ref") REFERENCES "tbls fk parent" ("b, key", a)
		);
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(`DROP TABLE tbls_fk_child, "tbls fk parent"`); err != nil {
			t.Error(err)
		}
	})

	sc := &schema.Schema{Name: "testdb"}
	if err := New(db).Analyze(sc); err != nil {
		t.Fatal(err)
	}
	for _, rel := range sc.Relations {
		if rel.Table.Name != "public.tbls_fk_child" {
			continue
		}
		if got, want := rel.ParentTable.Name, "public.tbls fk parent"; got != want {
			t.Errorf("parent table: got %q, want %q", got, want)
		}
		var cols, parentCols []string
		for _, c := range rel.Columns {
			cols = append(cols, c.Name)
		}
		for _, c := range rel.ParentColumns {
			parentCols = append(parentCols, c.Name)
		}
		if diff := cmp.Diff([]string{"b", `a"ref`}, cols); diff != "" {
			t.Errorf("child columns (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]string{"b, key", "a"}, parentCols); diff != "" {
			t.Errorf("parent columns (-want +got):\n%s", diff)
		}
		return
	}
	t.Fatal("foreign key from public.tbls_fk_child not found")
}

func TestAnalyzeForeignKeyToPartitionedTable(t *testing.T) {
	if _, err := db.Exec(`
		CREATE TABLE tbls_part_parent (id int PRIMARY KEY) PARTITION BY RANGE (id);
		CREATE TABLE tbls_part_parent_1 PARTITION OF tbls_part_parent FOR VALUES FROM (1) TO (10);
		CREATE TABLE tbls_part_parent_2 PARTITION OF tbls_part_parent FOR VALUES FROM (10) TO (20);
		CREATE TABLE tbls_part_child (
			parent_id int REFERENCES tbls_part_parent (id),
			direct_id int REFERENCES tbls_part_parent_1 (id)
		) PARTITION BY RANGE (parent_id);
		CREATE TABLE tbls_part_child_1 PARTITION OF tbls_part_child FOR VALUES FROM (1) TO (10);
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(`DROP TABLE tbls_part_child, tbls_part_parent`); err != nil {
			t.Error(err)
		}
	})

	sc := &schema.Schema{Name: "testdb"}
	if err := New(db).Analyze(sc); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, rel := range sc.Relations {
		if strings.HasPrefix(rel.Table.Name, "public.tbls_part_child") {
			got = append(got, fmt.Sprintf("%s.%s -> %s", rel.Table.Name, rel.Columns[0].Name, rel.ParentTable.Name))
		}
	}
	sort.Strings(got)
	want := []string{
		"public.tbls_part_child.direct_id -> public.tbls_part_parent_1",
		"public.tbls_part_child.parent_id -> public.tbls_part_parent",
		"public.tbls_part_child_1.direct_id -> public.tbls_part_parent_1",
		"public.tbls_part_child_1.parent_id -> public.tbls_part_parent",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("relations (-want +got):\n%s", diff)
	}
}

func TestAnalyzeVirtualGeneratedColumn(t *testing.T) {
	db18, err := dburl.Open("pg://postgres:pgpass@localhost:55418/testdb?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db18.Close() })

	sc := &schema.Schema{Name: "testdb"}
	if err := New(db18).Analyze(sc); err != nil {
		t.Fatal(err)
	}
	tbl, err := sc.FindTableByName("public.virtual_generated_columns")
	if err != nil {
		t.Fatal(err)
	}
	col, err := tbl.FindColumnByName("derived")
	if err != nil {
		t.Fatal(err)
	}
	if want := "GENERATED ALWAYS AS (base + 1) VIRTUAL"; col.ExtraDef != want {
		t.Errorf("got %q, want %q", col.ExtraDef, want)
	}
	if col.Default.Valid {
		t.Errorf("generated column has an ordinary default: %v", col.Default)
	}
}

func TestAnalyzeTemporalForeignKey(t *testing.T) {
	db18, err := dburl.Open("pg://postgres:pgpass@localhost:55418/testdb?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer db18.Close()

	driver := New(db18)
	sc := &schema.Schema{Name: "testdb"}
	if err := driver.Analyze(sc); err != nil {
		t.Fatal(err)
	}

	child, err := sc.FindTableByName("reservations")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := sc.FindTableByName("rooms")
	if err != nil {
		t.Fatal(err)
	}

	var rel *schema.Relation
	for _, r := range sc.Relations {
		if r.Def != "" && r.Table == child && r.ParentTable == parent {
			rel = r
		}
	}
	if rel == nil {
		t.Fatal("relation from reservations to rooms not found")
	}

	var gotCols []string
	for _, c := range rel.Columns {
		gotCols = append(gotCols, c.Name)
		if want, err := child.FindColumnByName(c.Name); err != nil || want != c {
			t.Errorf("relation column %q is not a column of %s", c.Name, child.Name)
		}
	}
	if diff := cmp.Diff(gotCols, []string{"room_id", "during"}); diff != "" {
		t.Error(diff)
	}

	var gotParentCols []string
	for _, c := range rel.ParentColumns {
		gotParentCols = append(gotParentCols, c.Name)
		if want, err := parent.FindColumnByName(c.Name); err != nil || want != c {
			t.Errorf("relation parent column %q is not a column of %s", c.Name, parent.Name)
		}
	}
	if diff := cmp.Diff(gotParentCols, []string{"id", "valid_at"}); diff != "" {
		t.Error(diff)
	}
}

func TestFunctionComment(t *testing.T) {
	defer func() {
		_, _ = db.Exec(`DROP FUNCTION IF EXISTS tbls_fn_comment(text)`)
		_, _ = db.Exec(`DROP FUNCTION IF EXISTS tbls_fn_comment(int)`)
	}()
	// Create the overloads in descending argument order so that creation order and argument order differ.
	if _, err := db.Exec(`CREATE FUNCTION tbls_fn_comment(a text) RETURNS int AS 'SELECT 1' LANGUAGE SQL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE FUNCTION tbls_fn_comment(a int) RETURNS int AS 'SELECT 2' LANGUAGE SQL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`COMMENT ON FUNCTION tbls_fn_comment(int) IS 'int version'`); err != nil {
		t.Fatal(err)
	}

	sc := &schema.Schema{Name: "testdb"}
	if err := New(db).Analyze(sc); err != nil {
		t.Fatal(err)
	}

	var got [][2]string
	var updated *schema.Function
	for _, f := range sc.Functions {
		switch f.Name {
		case "public.tbls_fn_comment":
			got = append(got, [2]string{f.Arguments, f.Comment})
		case "public.update_updated":
			updated = f
		}
	}
	want := [][2]string{{"a text", ""}, {"a integer", "int version"}}
	if diff := cmp.Diff(got, want); diff != "" {
		t.Error(diff)
	}
	if updated == nil {
		t.Fatal("public.update_updated not found")
	}
	wantComment := "Trigger function that automatically sets the updated column to the current timestamp whenever a row is updated."
	if updated.Comment != wantComment {
		t.Errorf("got %q, want %q", updated.Comment, wantComment)
	}
}
