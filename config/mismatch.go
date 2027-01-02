package config

import (
	"fmt"
	"strings"
)

// MismatchSection is the config section that refers to a missing object.
type MismatchSection string

const (
	// MismatchSectionRelations is the relations: section.
	MismatchSectionRelations MismatchSection = "relations"
	// MismatchSectionComments is the comments: section.
	MismatchSectionComments MismatchSection = "comments"
)

// MismatchKind is the kind of a missing object.
type MismatchKind string

const (
	// MismatchKindTable is a table.
	MismatchKindTable MismatchKind = "table"
	// MismatchKindColumn is a column.
	MismatchKindColumn MismatchKind = "column"
	// MismatchKindIndex is an index.
	MismatchKindIndex MismatchKind = "index"
	// MismatchKindConstraint is a constraint.
	MismatchKindConstraint MismatchKind = "constraint"
	// MismatchKindTrigger is a trigger.
	MismatchKindTrigger MismatchKind = "trigger"
)

// Mismatch is an object that the config refers to but the schema does not have.
type Mismatch struct {
	// Section is the config section that refers to the object.
	Section MismatchSection
	// Kind is the kind of the missing object.
	Kind MismatchKind
	// Table is the table name as written in the config, not the normalized name in the schema.
	Table string
	// Name is the name of the missing object. It equals Table when Kind is MismatchKindTable.
	Name string
}

// MismatchError reports every mismatch between the config and the schema.
// When a table is missing, only the table is reported, not the objects under it.
type MismatchError struct {
	// Mismatches has no duplicates. Those of relations: come first, then those of comments:.
	// Each section follows the order of its entries in the config.
	Mismatches []Mismatch
}

// Error returns a header with the number of mismatches, followed by one line per mismatch.
func (e *MismatchError) Error() string {
	noun := "mismatches"
	if len(e.Mismatches) == 1 {
		noun = "mismatch"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "found %d %s between the config and the data source", len(e.Mismatches), noun)
	for _, m := range e.Mismatches {
		if m.Kind == MismatchKindTable {
			fmt.Fprintf(&sb, "\n  [%s] not found table '%s'", m.Section, m.Table)
			continue
		}
		fmt.Fprintf(&sb, "\n  [%s] not found %s '%s' on table '%s'", m.Section, m.Kind, m.Name, m.Table)
	}
	return sb.String()
}
