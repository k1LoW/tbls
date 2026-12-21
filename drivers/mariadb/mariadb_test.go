//go:build mariadb

package mariadb

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	"github.com/google/go-cmp/cmp"
	_ "github.com/k1LoW/tbls/internal/dburlscheme"
	"github.com/k1LoW/tbls/schema"
	"github.com/xo/dburl"
)

var s *schema.Schema
var db *sql.DB

func TestMain(m *testing.M) {
	s = &schema.Schema{
		Name: "testdb",
	}
	db, _ = dburl.Open("maria://root:mypass@localhost:33309/testdb")
	defer db.Close()
	exit := m.Run()
	if exit != 0 {
		os.Exit(exit)
	}
}

func TestAnalyzeView(t *testing.T) {
	driver, err := New(db)
	if err != nil {
		t.Fatal(err)
	}

	err = driver.Analyze(s)
	if err != nil {
		t.Fatal(err)
	}
	view, _ := s.FindTableByName("post_comments")
	if got := view.Def; got == "" {
		t.Errorf("got not empty string.")
	}
}

func TestExtraDef(t *testing.T) {
	driver, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := driver.Analyze(s); err != nil {
		t.Fatal(err)
	}
	tbl, _ := s.FindTableByName("comments")
	{
		c, _ := tbl.FindColumnByName("id")
		got := c.ExtraDef
		if want := "auto_increment"; got != want {
			t.Errorf("got %v\nwant %v", got, want)
		}
	}
	{
		c, _ := tbl.FindColumnByName("post_id_desc")
		got := c.ExtraDef
		if want := "GENERATED ALWAYS AS `post_id` * -1 VIRTUAL"; got != want {
			t.Errorf("got %v\nwant %v", got, want)
		}
	}
}

func TestInfo(t *testing.T) {
	driver, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	d, err := driver.Info()
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "mariadb" {
		t.Errorf("got %v\nwant %v", d.Name, "mariadb")
	}
	if d.DatabaseVersion == "" {
		t.Errorf("got not empty string.")
	}
}

func TestTablesDifferingOnlyInCase(t *testing.T) {
	// MariaDB compares table names in information_schema case-insensitively, so the two tables below would
	// pick up each other's key parts unless the driver tells them apart by the exact name.
	drop := func() {
		for _, q := range []string{
			"DROP TABLE IF EXISTS `tbls_case`",
			"DROP TABLE IF EXISTS `TBLS_CASE`",
		} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	drop()
	t.Cleanup(drop)
	for _, q := range []string{
		"CREATE TABLE `tbls_case` (a int NOT NULL, b int NOT NULL, PRIMARY KEY (a, b), UNIQUE KEY uk (b, a))",
		"CREATE TABLE `TBLS_CASE` (a int NOT NULL, b int NOT NULL, PRIMARY KEY (b, a), UNIQUE KEY uk (a, b))",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	driver, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	sc := &schema.Schema{Name: "testdb"}
	if err := driver.Analyze(sc); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		table       string
		indexes     map[string]string
		constraints map[string]string
	}{
		{
			table: "tbls_case",
			indexes: map[string]string{
				"PRIMARY": "PRIMARY KEY (a, b) USING BTREE",
				"uk":      "UNIQUE KEY uk (b, a) USING BTREE",
			},
			constraints: map[string]string{
				"PRIMARY": "PRIMARY KEY (a, b)",
				"uk":      "UNIQUE KEY uk (b, a)",
			},
		},
		{
			table: "TBLS_CASE",
			indexes: map[string]string{
				"PRIMARY": "PRIMARY KEY (b, a) USING BTREE",
				"uk":      "UNIQUE KEY uk (a, b) USING BTREE",
			},
			constraints: map[string]string{
				"PRIMARY": "PRIMARY KEY (b, a)",
				"uk":      "UNIQUE KEY uk (a, b)",
			},
		},
	} {
		t.Run(tt.table, func(t *testing.T) {
			var tbl *schema.Table
			for _, st := range sc.Tables {
				if st.Name == tt.table {
					tbl = st
				}
			}
			if tbl == nil {
				t.Fatalf("table %q not found", tt.table)
			}
			gotIndexes := map[string]string{}
			for _, i := range tbl.Indexes {
				if _, dup := gotIndexes[i.Name]; dup {
					t.Errorf("duplicate index %q", i.Name)
				}
				gotIndexes[i.Name] = i.Def
			}
			if diff := cmp.Diff(tt.indexes, gotIndexes); diff != "" {
				t.Errorf("index definitions (-want +got):\n%s", diff)
			}
			gotConstraints := map[string]string{}
			for _, c := range tbl.Constraints {
				if _, dup := gotConstraints[c.Name]; dup {
					t.Errorf("duplicate constraint %q", c.Name)
				}
				gotConstraints[c.Name] = c.Def
			}
			if diff := cmp.Diff(tt.constraints, gotConstraints); diff != "" {
				t.Errorf("constraint definitions (-want +got):\n%s", diff)
			}
		})
	}
}
