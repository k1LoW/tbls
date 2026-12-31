package sqlite

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"regexp"

	"github.com/k1LoW/errors"
	"github.com/k1LoW/tbls/ddl"
	"github.com/k1LoW/tbls/schema"
	"github.com/samber/lo"
)

var reFTS = regexp.MustCompile(`(?i)USING\s+fts([345])`)

var shadowTables []string

// Sqlite struct.
type Sqlite struct {
	db *sql.DB
}

// New return new Sqlite.
func New(db *sql.DB) *Sqlite {
	return &Sqlite{
		db: db,
	}
}

type fk struct {
	ID                 string
	ForeignTableName   string
	ColumnNames        []string
	ForeignColumnNames []string
	OnUpdate           string
	OnDelete           string
	Match              string
}

// Analyze SQLite database schema.
func (l *Sqlite) Analyze(s *schema.Schema) (err error) {
	defer func() {
		err = errors.WithStack(err)
	}()
	d, err := l.Info()
	if err != nil {
		return errors.WithStack(err)
	}
	s.Driver = d

	// tables
	tableRows, err := l.db.Query(`
SELECT name, type, sql
FROM sqlite_master
WHERE name != 'sqlite_sequence' AND (type = 'table' OR type = 'view');`)
	if err != nil {
		return errors.WithStack(err)
	}
	defer tableRows.Close()

	relations := []*schema.Relation{}
	relationFKs := []*fk{} // relationFKs[i] is the foreign key of relations[i]

	tables := []*schema.Table{}
	for tableRows.Next() {
		var (
			tableName string
			tableType string
			tableDef  string
		)
		err := tableRows.Scan(&tableName, &tableType, &tableDef)
		if err != nil {
			return errors.WithStack(err)
		}

		if reFTS.MatchString(tableDef) {
		    tableType = "virtual table"
		    matches := reFTS.FindStringSubmatch(tableDef)
		    if len(matches) < 1 {
		        return fmt.Errorf("can not parse table definition: %s", tableDef)
		    }

		    switch matches[1] {
		    case "3":
		        // FTS3 shadow tables
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_content", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_segdir", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_segments", tableName))
		    case "4":
		        // FTS4 shadow tables
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_content", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_segdir", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_segments", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_stat", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_docsize", tableName))
		    case "5":
		        // FTS5 shadow tables
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_data", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_idx", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_docsize", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_config", tableName))
		        shadowTables = append(shadowTables, fmt.Sprintf("%s_content", tableName))
		    }
		}

		table := &schema.Table{
			Name: tableName,
			Type: tableType,
			Def:  tableDef,
		}

		// constraints
		constraints := []*schema.Constraint{}

		// columns
		// table_xinfo also lists generated columns, which table_info leaves out.
		columnRows, err := l.db.Query(fmt.Sprintf("PRAGMA table_xinfo(`%s`)", tableName))
		if err != nil {
			return errors.WithStack(err)
		}
		defer columnRows.Close()

		columns := []*schema.Column{}
		pkColumns := []string{}
		for columnRows.Next() {
			var (
				columnID      string
				columnName    string
				dataType      string
				columnNotNull string
				columnDefault sql.NullString
				columnPk      string
				columnHidden  int
			)
			err = columnRows.Scan(&columnID, &columnName, &dataType, &columnNotNull, &columnDefault, &columnPk, &columnHidden)
			if err != nil {
				return errors.WithStack(err)
			}
			// 1 is a hidden column of a virtual table; 2 and 3 are generated columns.
			if columnHidden == 1 {
				continue
			}
			column := &schema.Column{
				Name:     columnName,
				Type:     dataType,
				Nullable: convertColumnNullable(columnNotNull),
				Default:  columnDefault,
			}
			columns = append(columns, column)

			if columnPk != "0" {
				pkColumns = append(pkColumns, columnName)
			}
		}

		/// foreign keys
		fkMap := map[string]*fk{}
		fkSlice := []*fk{}

		foreignKeyRows, err := l.db.Query(fmt.Sprintf("PRAGMA foreign_key_list(`%s`)", tableName))
		if err != nil {
			return errors.WithStack(err)
		}
		defer foreignKeyRows.Close()
		for foreignKeyRows.Next() {
			var (
				foreignKeyID                string
				foreignKeySeq               string
				foreignKeyForeignTableName  string
				foreignKeyColumnName        string
				foreignKeyForeignColumnName sql.NullString
				foreignKeyOnUpdate          string
				foreignKeyOnDelete          string
				foreignKeyMatch             string
			)
			err = foreignKeyRows.Scan(
				&foreignKeyID,
				&foreignKeySeq,
				&foreignKeyForeignTableName,
				&foreignKeyColumnName,
				&foreignKeyForeignColumnName,
				&foreignKeyOnUpdate,
				&foreignKeyOnDelete,
				&foreignKeyMatch,
			)
			if err != nil {
				return errors.WithStack(err)
			}

			f, ok := fkMap[foreignKeyID]
			if !ok {
				f = &fk{
					ID:               foreignKeyID,
					ForeignTableName: foreignKeyForeignTableName,
					OnUpdate:         foreignKeyOnUpdate,
					OnDelete:         foreignKeyOnDelete,
					Match:            foreignKeyMatch,
				}
				fkMap[foreignKeyID] = f
			}
			f.ColumnNames = append(f.ColumnNames, foreignKeyColumnName)
			// The parent column is NULL for `REFERENCES parent` without a column list.
			if foreignKeyForeignColumnName.Valid {
				f.ForeignColumnNames = append(f.ForeignColumnNames, foreignKeyForeignColumnName.String)
			}
		}
		for _, f := range fkMap {
			fkSlice = append(fkSlice, f)
		}
		sort.SliceStable(fkSlice, func(i, j int) bool {
			return fkSlice[i].ID < fkSlice[j].ID
		})

		for _, f := range fkSlice {
			if len(f.ForeignColumnNames) == 0 {
				// A foreign key without parent columns refers to the primary key of the parent table.
				parentPKColumns, err := l.primaryKeyColumns(f.ForeignTableName)
				if err != nil {
					return errors.WithStack(err)
				}
				if len(parentPKColumns) != len(f.ColumnNames) {
					return fmt.Errorf("can not resolve the parent key of foreign key (%s) on %s: the primary key of %s has %d columns", strings.Join(f.ColumnNames, ", "), tableName, f.ForeignTableName, len(parentPKColumns))
				}
				f.ForeignColumnNames = parentPKColumns
			}
			foreignKeyDef := fmt.Sprintf("FOREIGN KEY (%s) REFERENCES %s (%s) ON UPDATE %s ON DELETE %s MATCH %s",
				strings.Join(f.ColumnNames, ", "), f.ForeignTableName, strings.Join(f.ForeignColumnNames, ", "), f.OnUpdate, f.OnDelete, f.Match) // #nosec
			constraint := &schema.Constraint{
				Name:              fmt.Sprintf("- (Foreign key ID: %s)", f.ID),
				Type:              schema.TypeFK,
				Def:               foreignKeyDef,
				Table:             &table.Name,
				Columns:           f.ColumnNames,
				ReferencedTable:   &f.ForeignTableName,
				ReferencedColumns: f.ForeignColumnNames,
			}
			relation := &schema.Relation{
				Table: table,
				Def:   foreignKeyDef,
			}
			relations = append(relations, relation)
			relationFKs = append(relationFKs, f)

			constraints = append(constraints, constraint)
		}

		hasPkIndex := false
		// indexes and constraints(UNIQUE, PRIMARY KEY)
		indexRows, err := l.db.Query(fmt.Sprintf("PRAGMA index_list(`%s`)", tableName))
		if err != nil {
			return errors.WithStack(err)
		}
		defer indexRows.Close()

		indexes := []*schema.Index{}
		for indexRows.Next() {
			var (
				indexID        string
				indexName      string
				indexIsUnique  string
				indexCreatedBy string
				indexPartial   string
				indexDef       string
			)
			err = indexRows.Scan(
				&indexID,
				&indexName,
				&indexIsUnique,
				&indexCreatedBy,
				&indexPartial,
			)
			if err != nil {
				return errors.WithStack(err)
			}

			var (
				colRank            string
				colRankWithinTable string
				col                sql.NullString
				cols               []string
			)
			row, err := l.db.Query(fmt.Sprintf("PRAGMA index_info(`%s`)", indexName))
			if err != nil {
				return errors.WithStack(err)
			}
			for row.Next() {
				err = row.Scan(
					&colRank,
					&colRankWithinTable,
					&col,
				)
				if err != nil {
					return errors.WithStack(err)
				}
				if col.Valid {
					cols = append(cols, col.String)
				}
			}

			switch indexCreatedBy {
			case "c":
				row, err := l.db.Query(`SELECT sql FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name = ?;
`, tableName, indexName)
				if err != nil {
					return errors.WithStack(err)
				}
				for row.Next() {
					err = row.Scan(
						&indexDef,
					)
					if err != nil {
						return errors.WithStack(err)
					}
				}
			case "u":
				indexDef = fmt.Sprintf("UNIQUE (%s)", strings.Join(cols, ", "))
				constraint := &schema.Constraint{
					Name:    indexName,
					Type:    "UNIQUE",
					Def:     indexDef,
					Table:   &table.Name,
					Columns: cols,
				}
				constraints = append(constraints, constraint)
			case "pk":
				hasPkIndex = true
				indexDef = fmt.Sprintf("PRIMARY KEY (%s)", strings.Join(cols, ", "))
				constraint := &schema.Constraint{
					Name:    indexName,
					Type:    "PRIMARY KEY",
					Def:     indexDef,
					Table:   &table.Name,
					Columns: cols,
				}
				constraints = append(constraints, constraint)
			}

			index := &schema.Index{
				Name:    indexName,
				Def:     indexDef,
				Table:   &table.Name,
				Columns: cols,
			}
			indexes = append(indexes, index)
		}

		if !hasPkIndex && len(pkColumns) > 0 {
			constraints = append([]*schema.Constraint{{
				Name:    strings.Join(pkColumns, ", "),
				Type:    "PRIMARY KEY",
				Def:     fmt.Sprintf("PRIMARY KEY (%s)", strings.Join(pkColumns, ", ")),
				Table:   &table.Name,
				Columns: pkColumns,
			}}, constraints...)
		}

		// triggers
		triggerRows, err := l.db.Query(`
SELECT name, sql FROM sqlite_master WHERE type = 'trigger' AND tbl_name = ? ORDER BY rowid;
`, tableName)
		if err != nil {
			return errors.WithStack(err)
		}
		defer triggerRows.Close()

		triggers := []*schema.Trigger{}
		for triggerRows.Next() {
			var (
				triggerName string
				triggerDef  string
			)
			err = triggerRows.Scan(&triggerName, &triggerDef)
			if err != nil {
				return errors.WithStack(err)
			}
			trigger := &schema.Trigger{
				Name: triggerName,
				Def:  triggerDef,
			}
			triggers = append(triggers, trigger)
		}

		table.Columns = columns
		table.Indexes = indexes

		// constraints(CHECK)
		checkConstraints := parseCheckConstraints(table, tableDef)
		constraints = append(constraints, checkConstraints...)

		table.Constraints = constraints
		table.Triggers = triggers

		tables = append(tables, table)
	}

	filtered := []*schema.Table{}
	for _, t := range tables {
		if !lo.Contains(shadowTables, t.Name) {
			filtered = append(filtered, t)
		}
	}

	s.Tables = filtered

	// Relations
	for i, r := range relations {
		f := relationFKs[i]
		for _, c := range f.ColumnNames {
			column, err := findColumn(r.Table, c)
			if err != nil {
				return err
			}
			r.Columns = append(r.Columns, column)
			column.ParentRelations = append(column.ParentRelations, r)
		}
		parentTable, err := findTable(s, f.ForeignTableName)
		if err != nil {
			return err
		}
		r.ParentTable = parentTable
		for _, c := range f.ForeignColumnNames {
			column, err := findColumn(parentTable, c)
			if err != nil {
				return err
			}
			r.ParentColumns = append(r.ParentColumns, column)
			column.ChildRelations = append(column.ChildRelations, r)
		}
	}

	s.Relations = relations

	// referenced tables of view
	for _, t := range s.Tables {
		if t.Type != "view" {
			continue
		}
		for _, rts := range ddl.ParseReferencedTables(t.Def) {
			rt, err := s.FindTableByName(rts)
			if err != nil {
				rt = &schema.Table{
					Name:     rts,
					External: true,
				}
			}
			t.ReferencedTables = append(t.ReferencedTables, rt)
		}
	}

	return nil
}

// Info return schema.Driver.
func (l *Sqlite) Info() (*schema.Driver, error) {
	var v string
	row := l.db.QueryRow(`SELECT sqlite_version();`)
	err := row.Scan(&v)
	if err != nil {
		return nil, err
	}

	d := &schema.Driver{
		Name:            "sqlite",
		DatabaseVersion: v,
	}
	return d, nil
}

// primaryKeyColumns returns the primary key columns of the table in key order.
func (l *Sqlite) primaryKeyColumns(tableName string) ([]string, error) {
	rows, err := l.db.Query(`SELECT name FROM pragma_table_info(?) WHERE pk > 0 ORDER BY pk;`, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		columns = append(columns, name)
	}
	return columns, rows.Err()
}

// findTable returns the table a foreign key refers to. SQLite identifiers are
// case-insensitive, so the REFERENCES clause may spell the name differently.
func findTable(s *schema.Schema, name string) (*schema.Table, error) {
	table, err := s.FindTableByName(name)
	if err == nil {
		return table, nil
	}
	for _, t := range s.Tables {
		if strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}
	return nil, err
}

// findColumn is findTable for the columns of a foreign key.
func findColumn(t *schema.Table, name string) (*schema.Column, error) {
	column, err := t.FindColumnByName(name)
	if err == nil {
		return column, nil
	}
	for _, c := range t.Columns {
		if strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return nil, err
}

func convertColumnNullable(str string) bool {
	return str != "1"
}

func parseCheckConstraints(table *schema.Table, sql string) []*schema.Constraint {
	// tokenize
	re := regexp.MustCompile(`\s+`)
	separator := "__SEP__"
	space := "__SP__"
	r1 := strings.NewReplacer("(", fmt.Sprintf("%s(%s", separator, separator), ")", fmt.Sprintf("%s)%s", separator, separator), ",", fmt.Sprintf("%s,%s", separator, separator))
	r2 := strings.NewReplacer(" ", fmt.Sprintf("%s%s%s", separator, space, separator))
	tokens := strings.Split(r1.Replace(r2.Replace(re.ReplaceAllString(sql, " "))), separator)

	r3 := strings.NewReplacer(space, " ")
	constraints := []*schema.Constraint{}
	def := ""
	counter := 0
	for _, v := range tokens {
		if counter == 0 && (v == "CHECK" || v == "check") {
			def = v
			continue
		}
		if def != "" && v == space {
			def = def + v
			continue
		}
		if def != "" && v == "(" {
			def = def + v
			counter = counter + 1
			continue
		}
		if def != "" && v == ")" {
			def = def + v
			counter = counter - 1
			if counter == 0 {
				replaced := r3.Replace(def)
				constraint := &schema.Constraint{
					Name:  "-",
					Type:  "CHECK",
					Def:   replaced,
					Table: &table.Name,
				}
				for _, c := range table.Columns {
					if strings.Count(replaced, c.Name) > strings.Count(replaced, fmt.Sprintf("%s(", c.Name)) { // to distinguish between 'length' and 'length('
						constraint.Columns = append(constraint.Columns, c.Name)
					}
				}

				constraints = append(constraints, constraint)
				def = ""
			}
			continue
		}
		if def != "" && counter > 0 {
			def = def + v
		}
	}

	return constraints
}
