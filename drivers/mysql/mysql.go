package mysql

import (
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aquasecurity/go-version/pkg/version"
	"github.com/k1LoW/errors"
	"github.com/k1LoW/tbls/ddl"
	"github.com/k1LoW/tbls/dict"
	"github.com/k1LoW/tbls/drivers"
	"github.com/k1LoW/tbls/schema"
)

var reFK = regexp.MustCompile(`FOREIGN KEY \((.+)\) REFERENCES ([^\s\)]+)\s?\(([^\)]+)\)`)
var reAI = regexp.MustCompile(` AUTO_INCREMENT=[\d]+`)
var supportGeneratedColumn = true
var supportCheckConstraint = true

// Mysql struct.
type Mysql struct {
	db        *sql.DB
	mariaMode bool

	// Show AUTO_INCREMENT with increment number
	showAutoIncrement bool

	// Hide the entire AUTO_INCREMENT clause
	hideAutoIncrement bool
}

func ShowAutoIcrrement() drivers.Option {
	return func(d drivers.Driver) error {
		switch d := d.(type) {
		case *Mysql:
			d.showAutoIncrement = true
		}
		return nil
	}
}

func HideAutoIcrrement() drivers.Option {
	return func(d drivers.Driver) error {
		switch d := d.(type) {
		case *Mysql:
			d.hideAutoIncrement = true
		}
		return nil
	}
}

// New return new Mysql.
func New(db *sql.DB, opts ...drivers.Option) (*Mysql, error) {
	m := &Mysql{
		db: db,
	}
	for _, opt := range opts {
		err := opt(m)
		if err != nil {
			return nil, err
		}
	}
	return m, nil
}

// Analyze MySQL database schema.
func (m *Mysql) Analyze(s *schema.Schema) error {
	d, err := m.Info()
	if err != nil {
		return errors.WithStack(err)
	}
	s.Driver = d

	supportFunctionalIndex := false
	if m.mariaMode {
		verGeneratedColumn, err := version.Parse("10.2")
		if err != nil {
			return err
		}
		verCheck, err := version.Parse("10.2.1")
		if err != nil {
			return err
		}
		splitted := strings.Split(s.Driver.DatabaseVersion, "-")
		v, err := version.Parse(splitted[0])
		if err != nil {
			return err
		}
		if v.LessThan(verGeneratedColumn) {
			supportGeneratedColumn = false
		}
		if v.LessThan(verCheck) {
			supportCheckConstraint = false
		}
	} else {
		verGeneratedColumn, err := version.Parse("5.7.6")
		if err != nil {
			return err
		}
		verCheck, err := version.Parse("8.0.16")
		if err != nil {
			return err
		}
		verFunctionalIndex, err := version.Parse("8.0.13")
		if err != nil {
			return err
		}
		v, err := version.Parse(s.Driver.DatabaseVersion)
		if err != nil {
			return err
		}
		supportFunctionalIndex = !v.LessThan(verFunctionalIndex)
		if v.LessThan(verGeneratedColumn) {
			supportGeneratedColumn = false
		}
		if v.LessThan(verCheck) {
			supportCheckConstraint = false
		}
	}

	// bulk get indexes
	// Table names are compared with BINARY for the same reason as in the constraints query below
	// The definition is assembled from per-part rows rather than with GROUP_CONCAT, because GROUP_CONCAT silently truncates at group_concat_max_len and expressions make long definitions realistic
	// Ordering by key_type keeps the index order the former GROUP BY produced
	// Parts are grouped with a map rather than by watching for a change between consecutive rows, because table_name is case-insensitive on MySQL 5.7 and MariaDB, so ORDER BY interleaves the rows of tables whose names differ only in case
	// A functional key part (MySQL 8.0.13+) has no column_name, its expression is in the expression column
	expressionPart := "NULL"
	if supportFunctionalIndex {
		expressionPart = "s.expression"
	}
	indexRows, err := m.db.Query(`
SELECT
s.table_name,
(CASE WHEN s.index_name='PRIMARY' AND s.non_unique=0 THEN 'PRIMARY KEY'
      WHEN s.index_name!='PRIMARY' AND s.non_unique=0 THEN 'UNIQUE KEY'
      WHEN s.non_unique=1 THEN 'KEY'
      ELSE null
  END) AS key_type,
s.index_name, s.column_name, `+expressionPart+`, s.index_type
FROM information_schema.statistics AS s
LEFT JOIN information_schema.columns AS c ON s.table_schema = c.table_schema AND BINARY s.table_name = BINARY c.table_name AND s.column_name = c.column_name
WHERE (BINARY s.table_name = BINARY c.table_name OR s.column_name IS NULL)
AND s.table_schema = ?
ORDER BY s.table_name, key_type, s.index_name, s.index_type, s.seq_in_index`, s.Name)
	if err != nil {
		return errors.WithStack(err)
	}
	defer indexRows.Close()

	type indexKey struct {
		tableName string
		indexName string
	}
	type indexEntry struct {
		tableName string
		keyType   string
		indexName string
		indexType string
		parts     []string
		columns   []string
	}
	indexEntries := []*indexEntry{}
	indexEntryMap := map[indexKey]*indexEntry{}
	for indexRows.Next() {
		var (
			tableName       string
			indexKeyType    string
			indexName       string
			indexColumnName sql.NullString
			indexExpression sql.NullString
			indexType       string
		)
		err = indexRows.Scan(&tableName, &indexKeyType, &indexName, &indexColumnName, &indexExpression, &indexType)
		if err != nil {
			return errors.WithStack(err)
		}
		key := indexKey{tableName: tableName, indexName: indexName}
		current, ok := indexEntryMap[key]
		if !ok {
			current = &indexEntry{
				tableName: tableName,
				keyType:   indexKeyType,
				indexName: indexName,
				indexType: indexType,
				parts:     []string{},
				columns:   []string{},
			}
			indexEntryMap[key] = current
			indexEntries = append(indexEntries, current)
		}
		switch {
		case indexColumnName.Valid:
			current.parts = append(current.parts, indexColumnName.String)
			current.columns = append(current.columns, indexColumnName.String)
		case indexExpression.Valid:
			current.parts = append(current.parts, fmt.Sprintf("(%s)", indexExpression.String))
		}
	}
	if err = indexRows.Err(); err != nil {
		return errors.WithStack(err)
	}

	tableIndexes := map[string][]*schema.Index{}
	for _, e := range indexEntries {
		var indexDef string
		if e.keyType == "PRIMARY KEY" {
			indexDef = fmt.Sprintf("%s (%s) USING %s", e.keyType, strings.Join(e.parts, ", "), e.indexType)
		} else {
			indexDef = fmt.Sprintf("%s %s (%s) USING %s", e.keyType, e.indexName, strings.Join(e.parts, ", "), e.indexType)
		}
		tableName := e.tableName
		tableIndexes[tableName] = append(tableIndexes[tableName], &schema.Index{
			Name:    e.indexName,
			Def:     indexDef,
			Table:   &tableName,
			Columns: e.columns,
		})
	}

	// bulk get triggers
	triggerRows, err := m.db.Query(`
SELECT
  event_object_table,
  trigger_name,
  action_timing,
  event_manipulation,
  event_object_table,
  action_orientation,
  action_statement
FROM information_schema.triggers
WHERE event_object_schema = ?
ORDER BY event_object_table, trigger_name
`, s.Name)
	if err != nil {
		return errors.WithStack(err)
	}
	defer triggerRows.Close()
	tableTriggers := map[string][]*schema.Trigger{}
	for triggerRows.Next() {
		var (
			tableName                string
			triggerName              string
			triggerActionTiming      string
			triggerEventManipulation string
			triggerEventObjectTable  string
			triggerActionOrientation string
			triggerActionStatement   string
			triggerDef               string
		)
		err = triggerRows.Scan(&tableName, &triggerName, &triggerActionTiming, &triggerEventManipulation, &triggerEventObjectTable, &triggerActionOrientation, &triggerActionStatement)
		if err != nil {
			return errors.WithStack(err)
		}
		triggerDef = fmt.Sprintf("CREATE TRIGGER %s %s %s ON %s\nFOR EACH %s\n%s", triggerName, triggerActionTiming, triggerEventManipulation, triggerEventObjectTable, triggerActionOrientation, triggerActionStatement)
		trigger := &schema.Trigger{
			Name: triggerName,
			Def:  triggerDef,
		}
		tableTriggers[tableName] = append(tableTriggers[tableName], trigger)
	}

	// bulk get columns and comments
	columnStmt := `
SELECT table_name, column_name, column_default, is_nullable, column_type, column_comment, extra, generation_expression
FROM information_schema.columns
WHERE table_schema = ? ORDER BY table_name, ordinal_position`
	if !supportGeneratedColumn {
		columnStmt = `
SELECT table_name, column_name, column_default, is_nullable, column_type, column_comment, extra
FROM information_schema.columns
WHERE table_schema = ? ORDER BY table_name, ordinal_position`
	}
	columnRows, err := m.db.Query(columnStmt, s.Name)
	if err != nil {
		return errors.WithStack(err)
	}
	defer columnRows.Close()
	tableColumns := map[string][]*schema.Column{}
	for columnRows.Next() {
		var (
			tableName      string
			columnName     string
			columnDefault  sql.NullString
			isNullable     string
			columnType     string
			columnComment  sql.NullString
			extra          sql.NullString
			generationExpr sql.NullString
		)
		if supportGeneratedColumn {
			err = columnRows.Scan(&tableName, &columnName, &columnDefault, &isNullable, &columnType, &columnComment, &extra, &generationExpr)
			if err != nil {
				return errors.WithStack(err)
			}
		} else {
			err = columnRows.Scan(&tableName, &columnName, &columnDefault, &isNullable, &columnType, &columnComment, &extra)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		extraDef := extra.String
		if generationExpr.String != "" {
			switch extraDef {
			case "VIRTUAL GENERATED":
				extraDef = fmt.Sprintf("GENERATED ALWAYS AS %s VIRTUAL", generationExpr.String)
			case "STORED GENERATED":
				extraDef = fmt.Sprintf("GENERATED ALWAYS AS %s STORED", generationExpr.String)
			default:
				extraDef = fmt.Sprintf("%s:%s", extraDef, generationExpr.String)
			}
		}
		column := &schema.Column{
			Name:     columnName,
			Type:     columnType,
			Nullable: convertColumnNullable(isNullable),
			Default:  columnDefault,
			Comment:  columnComment.String,
			ExtraDef: extraDef,
		}

		tableColumns[tableName] = append(tableColumns[tableName], column)
	}

	// tables and comments
	tableRows, err := m.db.Query(m.queryForTables(), s.Name)
	if err != nil {
		return errors.WithStack(err)
	}
	defer tableRows.Close()

	relations := []*schema.Relation{}

	tableMap := map[string]*schema.Table{}
	tableOrderMap := map[string]int{}
	tableOrder := 0
	tables := []*schema.Table{}
	for tableRows.Next() {
		var (
			tableName    string
			tableType    string
			tableComment string
		)
		err := tableRows.Scan(&tableName, &tableType, &tableComment)
		if err != nil {
			return errors.WithStack(err)
		}
		table := &schema.Table{
			Name:    tableName,
			Type:    tableType,
			Comment: tableComment,
		}

		// table definition
		if tableType == "BASE TABLE" {
			tableDefRows, err := m.db.Query(fmt.Sprintf("SHOW CREATE TABLE `%s`", tableName))
			if err != nil {
				return errors.WithStack(err)
			}
			defer tableDefRows.Close()
			for tableDefRows.Next() {
				var (
					tableName string
					tableDef  string
				)
				err := tableDefRows.Scan(&tableName, &tableDef)
				if err != nil {
					return errors.WithStack(err)
				}

				switch {
				case m.showAutoIncrement:
					table.Def = tableDef
				case m.hideAutoIncrement:
					table.Def = reAI.ReplaceAllLiteralString(tableDef, "")
				default:
					table.Def = reAI.ReplaceAllLiteralString(tableDef, " AUTO_INCREMENT=[Redacted by tbls]")
				}
			}
		}

		// view definition
		if tableType == "VIEW" {
			viewDefRows, err := m.db.Query(`
SELECT view_definition FROM information_schema.views
WHERE table_schema = ?
AND table_name = ?;
		`, s.Name, tableName)
			if err != nil {
				return errors.WithStack(err)
			}
			defer viewDefRows.Close()
			for viewDefRows.Next() {
				var tableDef string
				err := viewDefRows.Scan(&tableDef)
				if err != nil {
					return errors.WithStack(err)
				}
				table.Def = fmt.Sprintf("CREATE VIEW %s AS (%s)", tableName, tableDef)
			}
		}

		// indexes
		table.Indexes = tableIndexes[table.Name]

		// triggers
		table.Triggers = tableTriggers[table.Name]

		// columns and comments
		table.Columns = tableColumns[table.Name]

		tables = append(tables, table)
		tableMap[table.Name] = table
		tableOrderMap[table.Name] = tableOrder
		tableOrder++
	}

	// bulk get constraints (PRIMARY KEY, UNIQUE, FOREIGN KEY)
	// Table names are compared with BINARY because they are case-insensitive on MySQL 5.7 and MariaDB, where tables whose names differ only in case would otherwise join each other's rows
	constraintRows, err := m.db.Query(`
SELECT
  kcu.table_name,
  kcu.constraint_name,
  sub.constraint_type,
  kcu.column_name,
  kcu.referenced_table_schema,
  kcu.referenced_table_name,
  kcu.referenced_column_name,
  rc.update_rule,
  rc.delete_rule
FROM information_schema.key_column_usage AS kcu
LEFT JOIN information_schema.columns AS c ON kcu.table_schema = c.table_schema AND BINARY kcu.table_name = BINARY c.table_name AND kcu.column_name = c.column_name
LEFT JOIN information_schema.referential_constraints AS rc
  ON rc.constraint_schema = kcu.constraint_schema
  AND BINARY rc.table_name = BINARY kcu.table_name
  AND rc.constraint_name = kcu.constraint_name
  AND kcu.referenced_table_name IS NOT NULL
INNER JOIN
  (
   SELECT
   kcu.table_schema,
   kcu.table_name,
   kcu.constraint_name,
   kcu.column_name,
   kcu.referenced_table_name,
   (CASE WHEN kcu.referenced_table_name IS NOT NULL THEN 'FOREIGN KEY'
        WHEN c.column_key = 'PRI' AND kcu.constraint_name = 'PRIMARY' THEN 'PRIMARY KEY'
        WHEN c.column_key = 'PRI' AND kcu.constraint_name != 'PRIMARY' THEN 'UNIQUE'
        WHEN c.column_key = 'UNI' THEN 'UNIQUE'
        WHEN c.column_key = 'MUL' THEN 'UNIQUE'
        ELSE 'UNKNOWN'
   END) AS constraint_type
   FROM information_schema.key_column_usage AS kcu
   LEFT JOIN information_schema.columns AS c ON kcu.table_schema = c.table_schema AND BINARY kcu.table_name = BINARY c.table_name AND kcu.column_name = c.column_name
   WHERE kcu.ordinal_position = 1
  ) AS sub
ON kcu.constraint_name = sub.constraint_name
  AND kcu.table_schema = sub.table_schema
  AND BINARY kcu.table_name = BINARY sub.table_name
  AND (BINARY kcu.referenced_table_name = BINARY sub.referenced_table_name OR (kcu.referenced_table_name IS NULL AND sub.referenced_table_name IS NULL))
WHERE kcu.table_schema= ?
ORDER BY kcu.table_name, kcu.constraint_name, sub.constraint_type, kcu.referenced_table_schema, kcu.referenced_table_name, kcu.ordinal_position, kcu.position_in_unique_constraint`, s.Name)
	if err != nil {
		return errors.WithStack(err)
	}
	defer constraintRows.Close()

	// Columns are joined in Go rather than with GROUP_CONCAT, which silently truncates at group_concat_max_len
	type constraintKey struct {
		tableName      string
		constraintName string
		constraintType string
		refTableSchema string
		refTableName   string
	}
	type constraintEntry struct {
		constraintKey
		columns    []string
		refColumns []string
		updateRule sql.NullString
		deleteRule sql.NullString
	}
	constraintEntries := []*constraintEntry{}
	constraintEntryMap := map[constraintKey]*constraintEntry{}
	for constraintRows.Next() {
		var (
			tableName                string
			constraintName           string
			constraintType           string
			constraintColumnName     string
			constraintRefTableSchema sql.NullString
			constraintRefTableName   sql.NullString
			constraintRefColumnName  sql.NullString
			updateRule               sql.NullString
			deleteRule               sql.NullString
		)
		err = constraintRows.Scan(&tableName, &constraintName, &constraintType, &constraintColumnName, &constraintRefTableSchema, &constraintRefTableName, &constraintRefColumnName, &updateRule, &deleteRule)
		if err != nil {
			return errors.WithStack(err)
		}
		key := constraintKey{
			tableName:      tableName,
			constraintName: constraintName,
			constraintType: constraintType,
			refTableSchema: constraintRefTableSchema.String,
			refTableName:   constraintRefTableName.String,
		}
		e, ok := constraintEntryMap[key]
		if !ok {
			e = &constraintEntry{
				constraintKey: key,
			}
			constraintEntryMap[key] = e
			constraintEntries = append(constraintEntries, e)
		}
		e.columns = append(e.columns, constraintColumnName)
		if constraintRefColumnName.Valid {
			e.refColumns = append(e.refColumns, constraintRefColumnName.String)
		}
		if !e.updateRule.Valid {
			e.updateRule = updateRule
		}
		if !e.deleteRule.Valid {
			e.deleteRule = deleteRule
		}
	}
	if err = constraintRows.Err(); err != nil {
		return errors.WithStack(err)
	}

	for _, e := range constraintEntries {
		var constraintDef string
		tableName := e.tableName
		constraintName := e.constraintName
		constraintType := e.constraintType
		constraintColumnName := strings.Join(e.columns, ", ")
		constraintRefColumnName := strings.Join(e.refColumns, ", ")
		updateRule := e.updateRule
		deleteRule := e.deleteRule

		// Qualify the referenced table with its database name when it lives in another database,
		// otherwise it would be indistinguishable from a same-named table of the current one.
		constraintRefTable := e.refTableName
		if constraintRefTable != "" && e.refTableSchema != s.Name {
			constraintRefTable = fmt.Sprintf("%s.%s", e.refTableSchema, constraintRefTable)
		}

		switch constraintType {
		case "PRIMARY KEY":
			constraintDef = fmt.Sprintf("PRIMARY KEY (%s)", constraintColumnName)
		case "UNIQUE":
			constraintDef = fmt.Sprintf("UNIQUE KEY %s (%s)", constraintName, constraintColumnName)
		case "FOREIGN KEY":
			constraintType = schema.TypeFK
			constraintDef = fmt.Sprintf("FOREIGN KEY (%s) REFERENCES %s (%s)", constraintColumnName, constraintRefTable, constraintRefColumnName)
			relation := &schema.Relation{
				Table: tableMap[tableName],
				Def:   constraintDef,
			}
			relations = append(relations, relation)

			// Only enrich the constraint definition, not the existing relationship label.
			// RESTRICT and NO ACTION are equivalent to omitting the action in MySQL.
			if updateRule.Valid && updateRule.String != "RESTRICT" && updateRule.String != "NO ACTION" {
				constraintDef += " ON UPDATE " + updateRule.String
			}
			if deleteRule.Valid && deleteRule.String != "RESTRICT" && deleteRule.String != "NO ACTION" {
				constraintDef += " ON DELETE " + deleteRule.String
			}
		case "UNKNOWN":
			constraintDef = fmt.Sprintf("UNKNOWN CONSTRAINT (%s) (%s) (%s)", constraintColumnName, constraintRefTable, constraintRefColumnName)
		}

		constraint := &schema.Constraint{
			Name:    constraintName,
			Type:    constraintType,
			Def:     constraintDef,
			Table:   &tableName,
			Columns: e.columns,
		}
		if constraintRefTable != "" {
			constraint.ReferencedTable = &constraintRefTable
			constraint.ReferencedColumns = e.refColumns
		}

		tableMap[tableName].Constraints = append(tableMap[tableName].Constraints, constraint)
	}

	// bulk get constraints (CHECK)
	if supportCheckConstraint {
		constraintRows, err := m.db.Query(`
SELECT
  t.table_name,
  c.constraint_name,
  c.check_clause
FROM information_schema.check_constraints AS c
JOIN information_schema.table_constraints AS t ON c.constraint_schema = t.constraint_schema AND c.constraint_name = t.constraint_name
WHERE t.table_schema = ?
ORDER BY t.table_name, c.constraint_name
`, s.Name)
		if err != nil {
			return errors.WithStack(err)
		}
		defer constraintRows.Close()

		for constraintRows.Next() {
			var (
				tableName      string
				constraintName string
				checkClause    string
			)
			err = constraintRows.Scan(&tableName, &constraintName, &checkClause)
			if err != nil {
				return errors.WithStack(err)
			}
			constraint := &schema.Constraint{
				Name:  constraintName,
				Type:  "CHECK",
				Def:   fmt.Sprintf("CHECK (%s)", checkClause),
				Table: &tableName,
			}
			tableMap[tableName].Constraints = append(tableMap[tableName].Constraints, constraint)
		}
	}

	functions, err := m.getFunctions()
	if err != nil {
		return err
	}
	s.Functions = functions

	s.Tables = tables

	// Relations
	sort.SliceStable(relations, func(i, j int) bool {
		return tableOrderMap[relations[i].Table.Name] < tableOrderMap[relations[j].Table.Name]
	})
	for _, r := range relations {
		strColumns, strParentTable, strParentColumns, err := parseFK(r.Def)
		if err != nil {
			return err
		}
		for _, c := range strColumns {
			column, err := r.Table.FindColumnByName(c)
			if err != nil {
				return err
			}
			r.Columns = append(r.Columns, column)
			column.ParentRelations = append(column.ParentRelations, r)
		}
		parentTable, err := s.FindTableByName(strParentTable)
		if err != nil {
			// A foreign key can reference a table in another database, which is out of the scope of this schema.
			// Keep it as an external table with placeholder columns rather than failing the whole analysis.
			parentTable = &schema.Table{
				Name:     strParentTable,
				External: true,
			}
			for _, c := range strParentColumns {
				r.ParentColumns = append(r.ParentColumns, &schema.Column{Name: c})
			}
		} else {
			for _, c := range strParentColumns {
				column, err := parentTable.FindColumnByName(c)
				if err != nil {
					return err
				}
				r.ParentColumns = append(r.ParentColumns, column)
				column.ChildRelations = append(column.ChildRelations, r)
			}
		}
		r.ParentTable = parentTable
	}
	s.Relations = relations

	// referenced tables of view
	for _, t := range s.Tables {
		if t.Type != "VIEW" {
			continue
		}
		for _, rts := range ddl.ParseReferencedTables(t.Def) {
			rt, err := s.FindTableByName(strings.TrimPrefix(rts, fmt.Sprintf("%s.", s.Name)))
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

const queryFunctions = `SELECT r.routine_schema as database_name,
r.routine_name,
r.routine_type AS type,
r.data_type AS return_type,
GROUP_CONCAT(CONCAT(p.parameter_name, ' ', p.data_type) ORDER BY p.ordinal_position SEPARATOR '; ') AS parameter,
r.routine_comment AS comment
FROM information_schema.routines r
LEFT JOIN information_schema.parameters p
	 ON p.specific_schema = r.routine_schema
	 AND p.specific_name = r.specific_name
WHERE r.routine_schema NOT IN ('sys', 'information_schema', 'mysql', 'performance_schema')
GROUP BY r.routine_schema, r.routine_name, r.routine_type, r.data_type, r.routine_definition, r.routine_comment
ORDER BY r.routine_schema, r.routine_name, r.routine_type`

func (m *Mysql) getFunctions() ([]*schema.Function, error) {
	functions := []*schema.Function{}
	functionsResult, err := m.db.Query(queryFunctions)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer functionsResult.Close()

	for functionsResult.Next() {
		var (
			databaseName string
			name         string
			typeValue    string
			returnType   string
			arguments    sql.NullString
			comment      sql.NullString
		)
		err := functionsResult.Scan(&databaseName, &name, &typeValue, &returnType, &arguments, &comment)
		if err != nil {
			return functions, errors.WithStack(err)
		}
		subroutine := &schema.Function{
			Name:       name,
			Type:       typeValue,
			ReturnType: returnType,
			Arguments:  arguments.String,
			Comment:    comment.String,
		}

		functions = append(functions, subroutine)
	}
	return functions, nil
}

// Info return schema.Driver.
func (m *Mysql) Info() (*schema.Driver, error) {
	var v string
	row := m.db.QueryRow(`SELECT version();`)
	err := row.Scan(&v)
	if err != nil {
		return nil, err
	}

	name := "mysql"
	if m.mariaMode {
		name = "mariadb"
	}

	dct := dict.New()
	dct.Merge(map[string]string{
		"Functions": "Stored procedures and functions",
	})

	d := &schema.Driver{
		Name:            name,
		DatabaseVersion: v,
		Meta: &schema.DriverMeta{
			Dict: &dct,
		},
	}
	return d, nil
}

// EnableMariaMode enable mariaMode.
func (m *Mysql) EnableMariaMode() {
	m.mariaMode = true
}

func (m *Mysql) queryForTables() string {
	if m.mariaMode {
		return `
SELECT table_name, table_type, table_comment FROM information_schema.tables WHERE table_schema = ? ORDER BY table_name;`
	}
	return `
SELECT table_name, table_type, table_comment FROM information_schema.tables WHERE table_schema = ?;`
}

func convertColumnNullable(str string) bool {
	return str != "NO"
}

func parseFK(def string) (_ []string, _ string, _ []string, err error) {
	defer func() {
		err = errors.WithStack(err)
	}()
	result := reFK.FindAllStringSubmatch(def, -1)
	if len(result) < 1 || len(result[0]) < 4 {
		return nil, "", nil, fmt.Errorf("can not parse foreign key: %s", def)
	}
	strColumns := strings.Split(result[0][1], ", ")
	strParentTable := strings.Trim(result[0][2], `"`)
	strParentColumns := strings.Split(result[0][3], ", ")
	return strColumns, strParentTable, strParentColumns, nil
}
