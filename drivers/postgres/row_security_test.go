//go:build postgres

package postgres

import (
	"strings"
	"testing"

	"github.com/k1LoW/tbls/schema"
)

func TestAnalyzeRowSecurity(t *testing.T) {
	_, err := db.Exec(`
CREATE SCHEMA tbls_rls_fixture;
CREATE TABLE tbls_rls_fixture.events (id int);
ALTER TABLE tbls_rls_fixture.events ENABLE ROW LEVEL SECURITY;
ALTER TABLE tbls_rls_fixture.events FORCE ROW LEVEL SECURITY;
CREATE POLICY read_events ON tbls_rls_fixture.events FOR SELECT USING (id > 0);
CREATE POLICY write_events ON tbls_rls_fixture.events AS RESTRICTIVE FOR INSERT WITH CHECK (id > 0);
CREATE TABLE tbls_rls_fixture.closed (id int);
ALTER TABLE tbls_rls_fixture.closed ENABLE ROW LEVEL SECURITY;
CREATE TABLE tbls_rls_fixture.disabled (id int);
CREATE POLICY disabled_policy ON tbls_rls_fixture.disabled USING (id > 0);
CREATE TABLE tbls_rls_fixture.normal (id int);
`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DROP SCHEMA tbls_rls_fixture CASCADE"); err != nil {
			t.Error(err)
		}
	})

	sc := &schema.Schema{Name: "testdb"}
	if err := New(db).Analyze(sc); err != nil {
		t.Fatal(err)
	}
	load := func(name string) *schema.RowSecurity {
		t.Helper()
		tbl, err := sc.FindTableByName("tbls_rls_fixture." + name)
		if err != nil {
			t.Fatal(err)
		}
		return tbl.RowSecurity
	}
	events := load("events")
	if events == nil || !events.Enabled || !events.Forced || len(events.Policies) != 2 {
		t.Fatalf("unexpected row security for events: %+v", events)
	}
	read, write := events.Policies[0], events.Policies[1]
	if read.Name != "read_events" || !read.Permissive || read.Command != "SELECT" ||
		len(read.Roles) != 1 || read.Roles[0] != "public" ||
		!strings.Contains(read.Using, "id > 0") || read.WithCheck != "" {
		t.Errorf("unexpected SELECT policy: %+v", read)
	}
	if write.Name != "write_events" || write.Permissive || write.Command != "INSERT" ||
		write.Using != "" || !strings.Contains(write.WithCheck, "id > 0") {
		t.Errorf("unexpected INSERT policy: %+v", write)
	}
	if closed := load("closed"); closed == nil || !closed.Enabled || len(closed.Policies) != 0 {
		t.Errorf("unexpected enabled table without policies: %+v", closed)
	}
	if disabled := load("disabled"); disabled == nil || disabled.Enabled || len(disabled.Policies) != 1 {
		t.Errorf("unexpected disabled table with policy: %+v", disabled)
	}
	if normal := load("normal"); normal != nil {
		t.Errorf("ordinary table acquired row security metadata: %+v", normal)
	}
}
