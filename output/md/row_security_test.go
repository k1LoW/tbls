package md

import (
	"bytes"
	"strings"
	"testing"

	"github.com/k1LoW/tbls/config"
	"github.com/k1LoW/tbls/schema"
)

func TestOutputTableRowSecurity(t *testing.T) {
	cfg, err := config.New()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ER.Skip = true
	doc := New(cfg)
	tbl := &schema.Table{Name: "events", RowSecurity: &schema.RowSecurity{
		Enabled: true, Forced: true,
		Policies: []*schema.Policy{{
			Name: "read_events", Permissive: true, Command: "SELECT",
			Roles: []string{"public"}, Using: "flags | 1 > 0",
		}},
	}}
	var buf bytes.Buffer
	if err := doc.OutputTable(&buf, tbl); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Row-level security", "Enabled (FORCE ROW LEVEL SECURITY)", "read_events", "Permissive", "SELECT", "public", `flags \| 1 \> 0`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in:\n%s", want, buf.String())
		}
	}
	buf.Reset()
	tbl.RowSecurity = nil
	if err := doc.OutputTable(&buf, tbl); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Row-level security") {
		t.Fatal("row security heading shown for a table without row security metadata")
	}
}
