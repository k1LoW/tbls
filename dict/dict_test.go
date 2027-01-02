package dict

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestDelete(t *testing.T) {
	tests := []struct {
		in   map[string]string
		want int
	}{
		{
			in:   map[string]string{"a": "1", "b": "1", "c": "1"},
			want: 2,
		},
		{
			in:   map[string]string{"b": "1", "c": "1", "d": "1"},
			want: 3,
		},
	}

	for _, tt := range tests {
		a := New()
		for k, v := range tt.in {
			a.Store(k, v)
		}
		a.Delete("a")

		if len(a.Dump()) != tt.want {
			t.Errorf("got %v\nwant %v", len(a.Dump()), tt.want)
		}
	}
}

func TestMerge(t *testing.T) {
	tests := []struct {
		ain  map[string]string
		bin  map[string]string
		want int
	}{
		{
			ain:  map[string]string{"a": "1"},
			bin:  map[string]string{"b": "2"},
			want: 2,
		},
		{
			ain:  map[string]string{"a": "1", "b": "1"},
			bin:  map[string]string{"b": "2"},
			want: 2,
		},
		{
			ain:  map[string]string{"a": "1", "b": "1", "c": "1"},
			bin:  map[string]string{"b": "2"},
			want: 3,
		},
	}

	for _, tt := range tests {
		a := New()
		b := New()
		for k, v := range tt.ain {
			a.Store(k, v)
		}
		for k, v := range tt.bin {
			b.Store(k, v)
		}
		a.Merge(b.Dump())

		dumped := a.Dump()

		if len(dumped) != tt.want {
			t.Errorf("got %v\nwant %v", len(dumped), tt.want)
		}

		if want := "1"; a.Lookup("a") != want {
			t.Errorf("got %v\nwant %v", a.Lookup("a"), want)
		}

		if want := "2"; a.Lookup("b") != want {
			t.Errorf("got %v\nwant %v", a.Lookup("b"), want)
		}
	}
}

func TestMergeIfNotPresent(t *testing.T) {
	tests := []struct {
		ain  map[string]string
		bin  map[string]string
		want int
	}{
		{
			ain:  map[string]string{"a": "1", "b": "1"},
			bin:  map[string]string{"b": "2"},
			want: 2,
		},
		{
			ain:  map[string]string{"a": "1", "b": "1", "c": "1"},
			bin:  map[string]string{"b": "2"},
			want: 3,
		},
	}

	for _, tt := range tests {
		a := New()
		b := New()
		for k, v := range tt.ain {
			a.Store(k, v)
		}
		for k, v := range tt.bin {
			b.Store(k, v)
		}
		a.MergeIfNotPresent(b.Dump())

		dumped := a.Dump()

		if len(dumped) != tt.want {
			t.Errorf("got %v\nwant %v", len(dumped), tt.want)
		}

		if want := "1"; a.Lookup("a") != want {
			t.Errorf("got %v\nwant %v", a.Lookup("a"), want)
		}

		if want := "1"; a.Lookup("b") != want {
			t.Errorf("got %v\nwant %v", a.Lookup("b"), want)
		}
	}
}

func TestYAMLRoundTrip(t *testing.T) {
	// Mirrors config.Config: Dict is a value field with omitempty.
	type holder struct {
		Dict Dict `yaml:"dict,omitempty"`
	}

	var in holder
	if err := yaml.Unmarshal([]byte("dict:\n  Name: label\n"), &in); err != nil {
		t.Fatal(err)
	}
	out, err := yaml.Marshal(&in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "Name: label") {
		t.Errorf("dict entries lost on marshal: %q", out)
	}

	var back holder
	if err := yaml.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if got := back.Dict.Lookup("Name"); got != "label" {
		t.Errorf("round trip lookup = %q, want %q", got, "label")
	}

	// An empty Dict is still omitted.
	out, err = yaml.Marshal(&holder{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "dict") {
		t.Errorf("empty dict should be omitted: %q", out)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	type holder struct {
		Dict Dict `json:"dict"`
	}
	d := New()
	d.Store("Name", "label")
	out, err := json.Marshal(holder{Dict: d})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"Name":"label"`) {
		t.Errorf("dict entries lost on marshal: %q", out)
	}
	var back holder
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if got := back.Dict.Lookup("Name"); got != "label" {
		t.Errorf("round trip lookup = %q, want %q", got, "label")
	}
}

func TestZeroValueDict(t *testing.T) {
	var d Dict
	if got := d.Lookup("Name"); got != "Name" {
		t.Errorf("zero value lookup = %q, want %q", got, "Name")
	}
	d.Store("Name", "label")
	if got := d.Lookup("Name"); got != "label" {
		t.Errorf("lookup after store = %q, want %q", got, "label")
	}
	d.Delete("Name")
	if got := d.Lookup("Name"); got != "Name" {
		t.Errorf("lookup after delete = %q, want %q", got, "Name")
	}
}
