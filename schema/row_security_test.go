package schema

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestTableRowSecurityRoundTrip(t *testing.T) {
	tbl := Table{Name: "public.events", RowSecurity: &RowSecurity{
		Enabled: false, Forced: true,
		Policies: []*Policy{{
			Name: "write_events", Command: "INSERT", Roles: []string{"writer"},
			WithCheck: "id > 0",
		}},
	}}
	for _, format := range []struct {
		name      string
		marshal   func(interface{}) ([]byte, error)
		unmarshal func([]byte, interface{}) error
	}{
		{"json", json.Marshal, json.Unmarshal},
		{"yaml", yaml.Marshal, yaml.Unmarshal},
	} {
		t.Run(format.name, func(t *testing.T) {
			raw, err := format.marshal(tbl)
			if err != nil {
				t.Fatal(err)
			}
			var got Table
			if err := format.unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.RowSecurity, tbl.RowSecurity) {
				t.Fatalf("row security did not survive round trip: %s", raw)
			}
		})
	}
}
