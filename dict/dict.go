package dict

import (
	"encoding/json"
	"sync"

	"github.com/goccy/go-yaml"
)

type Dict struct {
	s *sync.Map `json:"-" yaml:"-"`
}

// New return Dict.
func New() Dict {
	return Dict{s: &sync.Map{}}
}

func (d *Dict) init() {
	if d.s == nil {
		d.s = &sync.Map{}
	}
}

// IsZero reports whether the Dict has no entries.
// It lets yaml `omitempty` omit an empty Dict while keeping a populated one.
func (d Dict) IsZero() bool {
	return len(d.Dump()) == 0
}

func (d *Dict) Lookup(k string) string {
	if d.s == nil {
		return k
	}
	if v, ok := d.s.Load(k); ok {
		if str, ok := v.(string); ok {
			return str
		}
	}
	return k
}

func (d *Dict) Store(k, v string) {
	d.init()
	d.s.Store(k, v)
}

func (d *Dict) Delete(k string) {
	if d.s == nil {
		return
	}
	d.s.Delete(k)
}

func (d *Dict) Range(f func(key, value interface{}) bool) {
	if d.s == nil {
		return
	}
	d.s.Range(f)
}

func (d *Dict) Merge(in map[string]string) {
	d.init()
	for k, v := range in {
		d.s.Store(k, v)
	}
}

func (d *Dict) MergeIfNotPresent(in map[string]string) {
	d.init()
	for k, v := range in {
		_, _ = d.s.LoadOrStore(k, v)
	}
}

func (d *Dict) Dump() map[string]string {
	dpd := make(map[string]string)
	if d.s == nil {
		return dpd
	}
	d.s.Range(func(k, v interface{}) bool {
		kk, ok := k.(string)
		if !ok {
			return false
		}
		vv, ok := v.(string)
		if !ok {
			return false
		}
		dpd[kk] = vv
		return true
	})
	return dpd
}

func (d Dict) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Dump())
}

func (d *Dict) UnmarshalJSON(data []byte) error {
	m := map[string]string{}
	err := json.Unmarshal(data, &m)
	if err != nil {
		return err
	}
	d.init()
	for k, v := range m {
		d.s.Store(k, v)
	}
	return nil
}

func (d Dict) MarshalYAML() ([]byte, error) {
	return yaml.Marshal(d.Dump())
}

func (d *Dict) UnmarshalYAML(data []byte) error {
	m := map[string]string{}
	err := yaml.Unmarshal(data, &m)
	if err != nil {
		return err
	}
	d.init()
	for k, v := range m {
		d.s.Store(k, v)
	}
	return nil
}
