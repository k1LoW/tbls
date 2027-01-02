package config

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/k1LoW/tbls/schema"
)

func TestMergeAdditionalDataMismatches(t *testing.T) {
	tests := []struct {
		name      string
		driver    *schema.Driver
		relations []AdditionalRelation
		comments  []AdditionalComment
		want      []Mismatch
	}{
		{
			name: "every kind in comments, in block order with sorted names",
			comments: []AdditionalComment{{
				Table:              "users",
				TriggerComments:    map[string]string{"trigger_b": "x", "trigger_a": "x"},
				ConstraintComments: map[string]string{"constraint_b": "x", "constraint_a": "x"},
				IndexComments:      map[string]string{"index_b": "x", "index_a": "x"},
				ColumnLabels:       map[string][]string{"label_b": {"x"}, "label_a": {"x"}},
				ColumnComments:     map[string]string{"phone": "x", "nickname": "x", "email": "x"},
			}, {
				Table:        "audit_logs",
				TableComment: "x",
			}},
			want: []Mismatch{
				{MismatchSectionComments, MismatchKindColumn, "users", "email"},
				{MismatchSectionComments, MismatchKindColumn, "users", "nickname"},
				{MismatchSectionComments, MismatchKindColumn, "users", "phone"},
				{MismatchSectionComments, MismatchKindColumn, "users", "label_a"},
				{MismatchSectionComments, MismatchKindColumn, "users", "label_b"},
				{MismatchSectionComments, MismatchKindIndex, "users", "index_a"},
				{MismatchSectionComments, MismatchKindIndex, "users", "index_b"},
				{MismatchSectionComments, MismatchKindConstraint, "users", "constraint_a"},
				{MismatchSectionComments, MismatchKindConstraint, "users", "constraint_b"},
				{MismatchSectionComments, MismatchKindTrigger, "users", "trigger_a"},
				{MismatchSectionComments, MismatchKindTrigger, "users", "trigger_b"},
				{MismatchSectionComments, MismatchKindTable, "audit_logs", "audit_logs"},
			},
		},
		{
			name: "entries follow the config order, not the name order",
			comments: []AdditionalComment{
				{Table: "zzz", TableComment: "x"},
				{Table: "aaa", TableComment: "x"},
			},
			want: []Mismatch{
				{MismatchSectionComments, MismatchKindTable, "zzz", "zzz"},
				{MismatchSectionComments, MismatchKindTable, "aaa", "aaa"},
			},
		},
		{
			name: "a missing table hides its columns",
			relations: []AdditionalRelation{
				{Table: "logs", Columns: []string{"user_id"}, ParentTable: "members", ParentColumns: []string{"id"}},
			},
			comments: []AdditionalComment{
				{Table: "logs", ColumnComments: map[string]string{"user_id": "x"}},
			},
			want: []Mismatch{
				{MismatchSectionRelations, MismatchKindTable, "logs", "logs"},
				{MismatchSectionRelations, MismatchKindTable, "members", "members"},
				{MismatchSectionComments, MismatchKindTable, "logs", "logs"},
			},
		},
		{
			name: "missing columns on both sides of a relation",
			relations: []AdditionalRelation{{
				Table:         "posts",
				Columns:       []string{"tenant_id", "user_id", "author_id"},
				ParentTable:   "users",
				ParentColumns: []string{"uuid", "id", "code"},
			}},
			want: []Mismatch{
				{MismatchSectionRelations, MismatchKindColumn, "posts", "tenant_id"},
				{MismatchSectionRelations, MismatchKindColumn, "posts", "author_id"},
				{MismatchSectionRelations, MismatchKindColumn, "users", "uuid"},
				{MismatchSectionRelations, MismatchKindColumn, "users", "code"},
			},
		},
		{
			name: "a missing table on one side and a missing column on the other",
			relations: []AdditionalRelation{
				{Table: "logs", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"uuid"}},
			},
			want: []Mismatch{
				{MismatchSectionRelations, MismatchKindTable, "logs", "logs"},
				{MismatchSectionRelations, MismatchKindColumn, "users", "uuid"},
			},
		},
		{
			name: "duplicates are reported once per section",
			relations: []AdditionalRelation{
				{Table: "posts", Columns: []string{"author_id"}, ParentTable: "users", ParentColumns: []string{"id"}},
				{Table: "posts", Columns: []string{"author_id"}, ParentTable: "posts", ParentColumns: []string{"id"}},
			},
			comments: []AdditionalComment{{
				Table:          "posts",
				ColumnComments: map[string]string{"author_id": "x", "slug": "x"},
				ColumnLabels:   map[string][]string{"author_id": {"x"}, "body": {"x"}},
			}},
			want: []Mismatch{
				{MismatchSectionRelations, MismatchKindColumn, "posts", "author_id"},
				{MismatchSectionComments, MismatchKindColumn, "posts", "author_id"},
				{MismatchSectionComments, MismatchKindColumn, "posts", "slug"},
				{MismatchSectionComments, MismatchKindColumn, "posts", "body"},
			},
		},
		{
			name:   "table names are reported as written in the config",
			driver: &schema.Driver{Name: "postgres", Meta: &schema.DriverMeta{CurrentSchema: "public"}},
			relations: []AdditionalRelation{
				{Table: "public.posts", Columns: []string{"author_id"}, ParentTable: "members", ParentColumns: []string{"id"}},
			},
			comments: []AdditionalComment{
				{Table: "public.users", ColumnComments: map[string]string{"nickname": "x"}},
			},
			want: []Mismatch{
				{MismatchSectionRelations, MismatchKindColumn, "public.posts", "author_id"},
				{MismatchSectionRelations, MismatchKindTable, "members", "members"},
				{MismatchSectionComments, MismatchKindColumn, "public.users", "nickname"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newMismatchTestConfig(t, tt.relations, tt.comments)
			s := newMismatchTestSchema()
			s.Driver = tt.driver
			err := c.MergeAdditionalData(s)
			var me *MismatchError
			if !errors.As(err, &me) {
				t.Fatalf("got %v, want *MismatchError", err)
			}
			if !slices.Equal(me.Mismatches, tt.want) {
				t.Errorf("got %v\nwant %v", me.Mismatches, tt.want)
			}
		})
	}
}

func TestMergeAdditionalDataAppliesMatchesAlongsideMismatches(t *testing.T) {
	c := newMismatchTestConfig(t,
		[]AdditionalRelation{
			{Table: "logs", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id"}},
			{Table: "posts", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id"}},
		},
		[]AdditionalComment{
			{Table: "logs", TableComment: "x"},
			{
				Table:              "users",
				TableComment:       "table comment",
				Labels:             []string{"table label"},
				ColumnComments:     map[string]string{"a_missing": "x", "id": "column comment", "z_missing": "x"},
				ColumnLabels:       map[string][]string{"a_missing": {"x"}, "id": {"column label"}},
				IndexComments:      map[string]string{"a_missing": "x", "users_idx": "index comment"},
				ConstraintComments: map[string]string{"a_missing": "x", "users_pk": "constraint comment"},
				TriggerComments:    map[string]string{"a_missing": "x", "users_trg": "trigger comment"},
			},
		},
	)
	s := newMismatchTestSchema()
	var me *MismatchError
	if err := c.MergeAdditionalData(s); !errors.As(err, &me) {
		t.Fatalf("got %v, want *MismatchError", err)
	}

	users, posts := s.Tables[0], s.Tables[1]
	if got := len(s.Relations); got != 1 {
		t.Fatalf("got %d relations, want 1", got)
	}
	r := s.Relations[0]
	if r.Table != posts || r.ParentTable != users {
		t.Errorf("got relation %s to %s, want posts to users", r.Table.Name, r.ParentTable.Name)
	}
	if got := posts.Columns[1].ParentRelations; !slices.Equal(got, []*schema.Relation{r}) {
		t.Errorf("got parent relations %v, want only the matching relation", got)
	}
	if got := users.Columns[0].ChildRelations; !slices.Equal(got, []*schema.Relation{r}) {
		t.Errorf("got child relations %v, want only the matching relation", got)
	}
	for _, tt := range []struct{ got, want string }{
		{users.Comment, "table comment"},
		{users.Columns[0].Comment, "column comment"},
		{users.Indexes[0].Comment, "index comment"},
		{users.Constraints[0].Comment, "constraint comment"},
		{users.Triggers[0].Comment, "trigger comment"},
	} {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
	if !users.Labels.Contains("table label") {
		t.Errorf("got table labels %v, want table label", users.Labels)
	}
	if !users.Columns[0].Labels.Contains("column label") {
		t.Errorf("got column labels %v, want column label", users.Columns[0].Labels)
	}
}

func TestMergeAdditionalDataMismatchedRelationLeavesSchemaUntouched(t *testing.T) {
	tests := []struct {
		name     string
		relation AdditionalRelation
	}{
		{"missing table", AdditionalRelation{Table: "logs", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id"}}},
		{"missing later column", AdditionalRelation{Table: "posts", Columns: []string{"user_id", "author_id"}, ParentTable: "users", ParentColumns: []string{"id"}}},
		{"missing parent table", AdditionalRelation{Table: "posts", Columns: []string{"user_id"}, ParentTable: "members", ParentColumns: []string{"id"}}},
		{"missing later parent column", AdditionalRelation{Table: "posts", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id", "uuid"}}},
		{"override", AdditionalRelation{Table: "posts", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"uuid"}, Override: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newMismatchTestConfig(t, []AdditionalRelation{tt.relation}, nil)
			s := newMismatchTestSchema()
			var me *MismatchError
			if err := c.MergeAdditionalData(s); !errors.As(err, &me) {
				t.Fatalf("got %v, want *MismatchError", err)
			}
			if got := len(s.Relations); got != 0 {
				t.Errorf("got %d relations, want 0", got)
			}
			for _, table := range s.Tables {
				for _, column := range table.Columns {
					if got := len(column.ParentRelations); got != 0 {
						t.Errorf("got %d parent relations on %s.%s, want 0", got, table.Name, column.Name)
					}
					if got := len(column.ChildRelations); got != 0 {
						t.Errorf("got %d child relations on %s.%s, want 0", got, table.Name, column.Name)
					}
				}
			}
		})
	}
}

func TestMergeAdditionalDataOtherErrorsAreNotMismatchError(t *testing.T) {
	mismatched := AdditionalRelation{Table: "logs", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id"}}
	tests := []struct {
		name    string
		invalid AdditionalRelation
		want    string
	}{
		{"no columns", AdditionalRelation{Table: "posts", ParentTable: "users", ParentColumns: []string{"id"}}, "columns and parentColumns are required"},
		{"invalid cardinality", AdditionalRelation{Table: "posts", Columns: []string{"user_id"}, Cardinality: "many", ParentTable: "users", ParentColumns: []string{"id"}}, "failed to add relation"},
		{"invalid parentCardinality", AdditionalRelation{Table: "posts", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id"}, ParentCardinality: "many"}, "failed to add relation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newMismatchTestConfig(t,
				[]AdditionalRelation{mismatched, tt.invalid},
				[]AdditionalComment{{Table: "logs", TableComment: "x"}},
			)
			err := c.MergeAdditionalData(newMismatchTestSchema())
			if err == nil {
				t.Fatal("got nil, want an error")
			}
			var me *MismatchError
			if errors.As(err, &me) {
				t.Errorf("got *MismatchError %v, want another error", me.Mismatches)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %q, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestMergeAdditionalDataWithoutMismatch(t *testing.T) {
	c := newMismatchTestConfig(t,
		[]AdditionalRelation{{Table: "posts", Columns: []string{"user_id"}, ParentTable: "users", ParentColumns: []string{"id"}}},
		[]AdditionalComment{{Table: "users", ColumnComments: map[string]string{"id": "x"}}},
	)
	if err := c.MergeAdditionalData(newMismatchTestSchema()); err != nil {
		t.Errorf("got %v, want nil", err)
	}
}

func TestModifySchemaReportsMismatches(t *testing.T) {
	tests := []struct {
		name     string
		comments []AdditionalComment
		want     []Mismatch
		wantMsg  string
	}{
		{
			name:     "one",
			comments: []AdditionalComment{{Table: "audit_logs", TableComment: "x"}},
			want:     []Mismatch{{MismatchSectionComments, MismatchKindTable, "audit_logs", "audit_logs"}},
			wantMsg: `found 1 mismatch between the config and the data source
  [comments] not found table 'audit_logs'`,
		},
		{
			name: "several",
			comments: []AdditionalComment{
				{Table: "users", ColumnComments: map[string]string{"phone": "x", "nickname": "x"}},
				{Table: "audit_logs", TableComment: "x"},
			},
			want: []Mismatch{
				{MismatchSectionComments, MismatchKindColumn, "users", "nickname"},
				{MismatchSectionComments, MismatchKindColumn, "users", "phone"},
				{MismatchSectionComments, MismatchKindTable, "audit_logs", "audit_logs"},
			},
			wantMsg: `found 3 mismatches between the config and the data source
  [comments] not found column 'nickname' on table 'users'
  [comments] not found column 'phone' on table 'users'
  [comments] not found table 'audit_logs'`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newMismatchTestConfig(t, nil, tt.comments)
			err := c.ModifySchema(newMismatchTestSchema())
			var me *MismatchError
			if !errors.As(err, &me) {
				t.Fatalf("got %v, want *MismatchError", err)
			}
			if !slices.Equal(me.Mismatches, tt.want) {
				t.Errorf("got %v\nwant %v", me.Mismatches, tt.want)
			}
			if got := err.Error(); got != tt.wantMsg {
				t.Errorf("got %q\nwant %q", got, tt.wantMsg)
			}
		})
	}
}

func newMismatchTestConfig(t *testing.T, relations []AdditionalRelation, comments []AdditionalComment) *Config {
	t.Helper()
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	c.Relations = relations
	c.Comments = comments
	return c
}

func newMismatchTestSchema() *schema.Schema {
	return &schema.Schema{
		Name: "testschema",
		Tables: []*schema.Table{
			{
				Name:        "users",
				Columns:     []*schema.Column{{Name: "id", Type: "int"}},
				Indexes:     []*schema.Index{{Name: "users_idx"}},
				Constraints: []*schema.Constraint{{Name: "users_pk"}},
				Triggers:    []*schema.Trigger{{Name: "users_trg"}},
			},
			{
				Name:    "posts",
				Columns: []*schema.Column{{Name: "id", Type: "int"}, {Name: "user_id", Type: "int"}},
			},
		},
	}
}
