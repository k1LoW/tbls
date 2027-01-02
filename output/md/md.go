package md

import (
	"bytes"
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/template"

	"github.com/k1LoW/errors"
	"github.com/k1LoW/tbls/config"
	"github.com/k1LoW/tbls/output"
	"github.com/k1LoW/tbls/output/mermaid"
	"github.com/k1LoW/tbls/schema"
	"github.com/mattn/go-runewidth"
	"github.com/pmezard/go-difflib/difflib"
	"github.com/samber/lo"
	"gitlab.com/golang-commonmark/mdurl"
)

// mdEscRep is a replacer for markdown escape.
// Add when a case of actual display collapse appears.
var mdEscRep = strings.NewReplacer(`|`, `\|`, "<", `\<`, ">", `\>`)

// mdDefEscRep is mdEscRep plus the backslash, for text that is not Markdown.
var mdDefEscRep = strings.NewReplacer(`\`, `\\`, `|`, `\|`, "<", `\<`, ">", `\>`)

// mdCodeEscRep is a replacer for the inside of a code span in a table cell.
// Only the pipe is escaped, because GFM resolves `\|` before it parses inlines
// and shows any other backslash in a code span literally.
var mdCodeEscRep = strings.NewReplacer(`|`, `\|`)

var (
	mdURLSchemeRe = regexp.MustCompile(`(^|[ \t\r\n(<'"=])https?$`)
	mdURLHostRe   = regexp.MustCompile(`^://[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*/`)
)

const (
	// Only ASCII spaces end an autolink on GitHub.
	asciiSpace = " \t\n\v\f\r"
	asciiPunct = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
)

var _ output.Output = &Md{}

//go:embed templates/*
var tmpl embed.FS

// Md struct.
type Md struct {
	config *config.Config
	tmpl   embed.FS
}

// New return Md.
func New(c *config.Config) *Md {
	return &Md{
		config: c,
		tmpl:   tmpl,
	}
}

// OutputSchema output .md format for all tables.
func (m *Md) OutputSchema(wr io.Writer, s *schema.Schema) error {
	ts, err := m.indexTemplate()
	if err != nil {
		return errors.WithStack(err)
	}
	tmpl := template.Must(template.New("index").Funcs(output.Funcs(&m.config.MergedDict)).Parse(ts))
	templateData := m.makeSchemaTemplateData(s)
	templateData["er"] = !m.config.ER.Skip
	templateData["showOnlyFirstParagraph"] = m.config.Format.ShowOnlyFirstParagraph
	switch m.config.ER.Format {
	case "mermaid":
		buf := new(bytes.Buffer)
		mmd := mermaid.New(m.config)
		if err := mmd.OutputSchema(buf, s); err != nil {
			return err
		}
		templateData["erDiagram"] = fmt.Sprintf("```mermaid\n%s```", buf.String())
	default:
		templateData["erDiagram"] = fmt.Sprintf("![er](%sschema.%s)", m.config.BaseURL, m.config.ER.Format)
	}
	if err := tmpl.Execute(wr, templateData); err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// OutputTable output md format for table.
func (m *Md) OutputTable(wr io.Writer, t *schema.Table) error {
	ts, err := m.tableTemplate()
	if err != nil {
		return errors.WithStack(err)
	}
	tmpl := template.Must(template.New(t.Name).Funcs(output.Funcs(&m.config.MergedDict)).Parse(ts))
	templateData := m.makeTableTemplateData(t)
	templateData["er"] = !m.config.ER.Skip
	switch m.config.ER.Format {
	case "mermaid":
		buf := new(bytes.Buffer)
		mmd := mermaid.New(m.config)
		if err := mmd.OutputTable(buf, t); err != nil {
			return err
		}
		templateData["erDiagram"] = fmt.Sprintf("```mermaid\n%s```", buf.String())
	default:
		templateData["erDiagram"] = fmt.Sprintf("![er](%s%s.%s)", m.config.BaseURL, mdurl.Encode(t.Name), m.config.ER.Format)
	}

	if err := tmpl.Execute(wr, templateData); err != nil {
		return errors.WithStack(err)
	}

	return nil
}

// OutputViewpoint output md format for viewpoint.
func (m *Md) OutputViewpoint(wr io.Writer, i int, v *schema.Viewpoint) error {
	ts, err := m.viewpointTemplate()
	if err != nil {
		return errors.WithStack(err)
	}
	tmpl := template.Must(template.New("viewpoint").Funcs(output.Funcs(&m.config.MergedDict)).Parse(ts))
	templateData, err := m.makeViewpointTemplateData(v)
	if err != nil {
		return errors.WithStack(err)
	}
	templateData["er"] = !m.config.ER.Skip
	switch m.config.ER.Format {
	case "mermaid":
		buf := new(bytes.Buffer)
		mmd := mermaid.New(m.config)
		if err := mmd.OutputSchema(buf, v.Schema); err != nil {
			return err
		}
		templateData["erDiagram"] = fmt.Sprintf("```mermaid\n%s```", buf.String())
	default:
		templateData["erDiagram"] = fmt.Sprintf("![er](%s%s.%s)", m.config.BaseURL, mdurl.Encode(schema.ViewpointName(v.ID, i)), m.config.ER.Format)
	}
	if err := tmpl.Execute(wr, templateData); err != nil {
		return errors.WithStack(err)
	}
	return nil
}

// Output generate markdown files.
func Output(s *schema.Schema, c *config.Config, force bool) (e error) {
	docPath := c.DocPath

	fullPath, err := filepath.Abs(docPath)
	if err != nil {
		return errors.WithStack(err)
	}

	if !force && outputExists(s, fullPath) {
		return errors.New("output files already exists")
	}

	err = os.MkdirAll(fullPath, 0755) // #nosec
	if err != nil {
		return errors.WithStack(err)
	}

	// README.md
	f, err := os.Create(filepath.Clean(filepath.Join(fullPath, "README.md")))
	defer func() {
		err := f.Close()
		if err != nil {
			e = err
		}
	}()
	if err != nil {
		return errors.WithStack(err)
	}
	md := New(c)
	if err := md.OutputSchema(f, s); err != nil {
		return errors.WithStack(err)
	}
	fmt.Printf("%s\n", filepath.Join(docPath, "README.md"))

	// tables
	for _, t := range s.Tables {
		f, err := os.Create(filepath.Clean(filepath.Join(fullPath, fmt.Sprintf("%s.md", t.Name))))
		if err != nil {
			_ = f.Close()
			return errors.WithStack(err)
		}
		if err := md.OutputTable(f, t); err != nil {
			_ = f.Close()
			return errors.WithStack(err)
		}
		fmt.Printf("%s\n", filepath.Join(docPath, fmt.Sprintf("%s.md", t.Name)))
		if err := f.Close(); err != nil {
			return errors.WithStack(err)
		}
	}

	// viewpoints
	for i, v := range s.Viewpoints {
		fn := fmt.Sprintf("%s.md", schema.ViewpointName(v.ID, i))
		f, err := os.Create(filepath.Clean(filepath.Join(fullPath, fn)))
		if err != nil {
			_ = f.Close()
			return errors.WithStack(err)
		}
		if err := md.OutputViewpoint(f, i, v); err != nil {
			_ = f.Close()
			return errors.WithStack(err)
		}
		fmt.Printf("%s\n", filepath.Join(docPath, fn))
		if err := f.Close(); err != nil {
			return errors.WithStack(err)
		}
	}

	return nil
}

// DiffSchemas show diff databases.
func DiffSchemas(s, s2 *schema.Schema, c, c2 *config.Config) (string, error) {
	var diff string
	md := New(c)
	md2 := New(c2)

	// README.md
	a := new(bytes.Buffer)
	if err := md.OutputSchema(a, s); err != nil {
		return "", errors.WithStack(err)
	}

	b := new(bytes.Buffer)
	if err := md2.OutputSchema(b, s2); err != nil {
		return "", errors.WithStack(err)
	}

	mdsnA, err := c.MaskedDSN()
	if err != nil {
		return "", errors.WithStack(err)
	}
	from := fmt.Sprintf("tbls doc %s", mdsnA)

	mdsnB, err := c2.MaskedDSN()
	if err != nil {
		return "", errors.WithStack(err)
	}
	to := fmt.Sprintf("tbls doc %s", mdsnB)

	d := difflib.UnifiedDiff{
		A:        difflib.SplitLines(a.String()),
		B:        difflib.SplitLines(b.String()),
		FromFile: from,
		ToFile:   to,
		Context:  3,
	}

	text, _ := difflib.GetUnifiedDiffString(d)
	if text != "" {
		diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
		diff += text
	}

	// tables
	diffed := map[string]struct{}{}
	for _, t := range s.Tables {

		tName := t.Name
		diffed[tName] = struct{}{}

		a := new(bytes.Buffer)
		if err := md.OutputTable(a, t); err != nil {
			return "", errors.WithStack(err)
		}
		from := fmt.Sprintf("%s %s", mdsnA, tName)

		b := new(bytes.Buffer)
		t2, err := s2.FindTableByName(tName)
		if err == nil {
			if err := md2.OutputTable(b, t2); err != nil {
				return "", errors.WithStack(err)
			}
		}
		to := fmt.Sprintf("%s %s", mdsnB, tName)

		d := difflib.UnifiedDiff{
			A:        difflib.SplitLines(a.String()),
			B:        difflib.SplitLines(b.String()),
			FromFile: from,
			ToFile:   to,
			Context:  3,
		}

		text, _ := difflib.GetUnifiedDiffString(d)
		if text != "" {
			diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
			diff += text
		}
	}
	for _, t := range s2.Tables {
		tName := t.Name
		if _, ok := diffed[tName]; ok {
			continue
		}
		a := ""
		from := fmt.Sprintf("%s %s", mdsnA, tName)

		b := new(bytes.Buffer)
		if err := md2.OutputTable(b, t); err != nil {
			return "", errors.WithStack(err)
		}
		to := fmt.Sprintf("%s %s", mdsnB, tName)

		d := difflib.UnifiedDiff{
			A:        difflib.SplitLines(a),
			B:        difflib.SplitLines(b.String()),
			FromFile: from,
			ToFile:   to,
			Context:  3,
		}

		text, _ := difflib.GetUnifiedDiffString(d)
		if text != "" {
			diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
			diff += text
		}
	}

	return diff, nil
}

// DiffSchemaAndDocs show diff markdown files and database.
func DiffSchemaAndDocs(docPath string, s *schema.Schema, c *config.Config) (string, error) {
	var diff string
	fullPath, err := filepath.Abs(docPath)
	if err != nil {
		return "", errors.WithStack(err)
	}
	diffed := map[string]struct{}{}

	// README.md
	md := New(c)
	buf := new(bytes.Buffer)
	if err := md.OutputSchema(buf, s); err != nil {
		return "", errors.WithStack(err)
	}

	targetPath := filepath.Join(fullPath, "README.md")
	a, err := os.ReadFile(filepath.Clean(targetPath))
	if err != nil {
		a = []byte{}
	}

	mdsn, err := c.MaskedDSN()
	if err != nil {
		return "", errors.WithStack(err)
	}
	to := fmt.Sprintf("tbls doc %s", mdsn)

	from := filepath.Join(docPath, "README.md")

	d := difflib.UnifiedDiff{
		A:        difflib.SplitLines(string(a)),
		B:        difflib.SplitLines(buf.String()),
		FromFile: from,
		ToFile:   to,
		Context:  3,
	}

	text, _ := difflib.GetUnifiedDiffString(d)
	if text != "" {
		diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
		diff += text
	}
	diffed["README.md"] = struct{}{}

	// tables
	for _, t := range s.Tables {
		buf := new(bytes.Buffer)
		to := fmt.Sprintf("%s %s", mdsn, t.Name)
		if err := md.OutputTable(buf, t); err != nil {
			return "", errors.WithStack(err)
		}
		fn := fmt.Sprintf("%s.md", t.Name)
		targetPath := filepath.Join(fullPath, fn)
		a, err := os.ReadFile(filepath.Clean(targetPath))
		if err != nil {
			a = []byte{}
		}
		from := filepath.Join(docPath, fn)

		d := difflib.UnifiedDiff{
			A:        difflib.SplitLines(string(a)),
			B:        difflib.SplitLines(buf.String()),
			FromFile: from,
			ToFile:   to,
			Context:  3,
		}

		text, _ := difflib.GetUnifiedDiffString(d)
		if text != "" {
			diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
			diff += text
		}
		diffed[fn] = struct{}{}
	}

	// viewpoints
	for i, v := range s.Viewpoints {
		buf := new(bytes.Buffer)
		n := schema.ViewpointName(v.ID, i)
		fn := fmt.Sprintf("%s.md", n)
		to := fmt.Sprintf("%s %s", mdsn, n)
		if err := md.OutputViewpoint(buf, i, v); err != nil {
			return "", errors.WithStack(err)
		}
		targetPath := filepath.Join(fullPath, fn)
		a, err := os.ReadFile(filepath.Clean(targetPath))
		if err != nil {
			a = []byte{}
		}
		from := filepath.Join(docPath, fn)

		d := difflib.UnifiedDiff{
			A:        difflib.SplitLines(string(a)),
			B:        difflib.SplitLines(buf.String()),
			FromFile: from,
			ToFile:   to,
			Context:  3,
		}

		text, _ := difflib.GetUnifiedDiffString(d)
		if text != "" {
			diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
			diff += text
		}
		diffed[fn] = struct{}{}
	}

	files, err := os.ReadDir(fullPath)
	if err != nil {
		return "", errors.WithStack(err)
	}
	for _, f := range files {
		if _, ok := diffed[f.Name()]; ok {
			continue
		}
		if filepath.Ext(f.Name()) != ".md" {
			continue
		}

		fname := f.Name()
		targetPath := filepath.Join(fullPath, fname)
		a, err := os.ReadFile(filepath.Clean(targetPath))
		if err != nil {
			return "", errors.WithStack(err)
		}
		from := filepath.Join(docPath, f.Name())

		b := ""
		to := fmt.Sprintf("%s %s", mdsn, filepath.Base(fname[:len(fname)-len(filepath.Ext(fname))]))

		d := difflib.UnifiedDiff{
			A:        difflib.SplitLines(string(a)),
			B:        difflib.SplitLines(b),
			FromFile: from,
			ToFile:   to,
			Context:  3,
		}

		text, _ := difflib.GetUnifiedDiffString(d)
		if text != "" {
			diff += fmt.Sprintf("diff '%s' '%s'\n", from, to)
			diff += text
		}
	}
	return diff, nil
}

func (m *Md) indexTemplate() (string, error) {
	if m.config.Templates.MD.Index != "" {
		tb, err := os.ReadFile(m.config.Templates.MD.Index)
		if err != nil {
			return "", errors.WithStack(err)
		}
		return string(tb), nil
	}
	tb, err := m.tmpl.ReadFile("templates/index.md.tmpl")
	if err != nil {
		return "", errors.WithStack(err)
	}
	return string(tb), nil
}

func (m *Md) tableTemplate() (string, error) {
	if m.config.Templates.MD.Table != "" {
		tb, err := os.ReadFile(m.config.Templates.MD.Table)
		if err != nil {
			return "", errors.WithStack(err)
		}
		return string(tb), nil
	}
	tb, err := m.tmpl.ReadFile("templates/table.md.tmpl")
	if err != nil {
		return "", errors.WithStack(err)
	}
	return string(tb), nil
}

func (m *Md) viewpointTemplate() (string, error) {
	if m.config.Templates.MD.Viewpoint != "" {
		tb, err := os.ReadFile(m.config.Templates.MD.Viewpoint)
		if err != nil {
			return "", errors.WithStack(err)
		}
		return string(tb), nil
	}
	tb, err := m.tmpl.ReadFile("templates/viewpoint.md.tmpl")
	if err != nil {
		return "", errors.WithStack(err)
	}
	return string(tb), nil
}

func (m *Md) makeSchemaTemplateData(s *schema.Schema) map[string]interface{} {
	number := m.config.Format.Number
	adjust := m.config.Format.Adjust
	showOnlyFirstParagraph := m.config.Format.ShowOnlyFirstParagraph
	hasTableWithLabels := s.HasTableWithLabels()

	// Tables
	tablesData := m.tablesData(s.Tables, number, adjust, showOnlyFirstParagraph, hasTableWithLabels)

	// Functions
	functionsData := m.functionsData(s.Functions, number, adjust, s.HasFunctionWithComment())

	// Viewpoints
	viewpointsData := m.viewpointsData(s.Viewpoints, number, adjust, showOnlyFirstParagraph)

	// Enums
	enumData := m.enumData(s.Enums, number, adjust)

	return map[string]interface{}{
		"Schema":     s,
		"Tables":     tablesData,
		"Functions":  functionsData,
		"Viewpoints": viewpointsData,
		"Enums":      enumData,
	}
}

func (m *Md) makeTableTemplateData(t *schema.Table) map[string]interface{} {
	number := m.config.Format.Number
	adjust := m.config.Format.Adjust
	hideColumns := m.config.Format.HideColumnsWithoutValues
	showOnlyFirstParagraph := m.config.Format.ShowOnlyFirstParagraph

	// Columns
	columnsData := [][]string{}
	columnsHeader := []string{}
	columnsHeaderLine := []string{}
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, true, "Name")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, true, "Type")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, true, "Default")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, true, "Nullable")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnExtraDef, hideColumns), "Extra Definition")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnOccurrences, hideColumns), "Occurrences")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnPercents, hideColumns), "Percents")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnChildren, hideColumns), "Children")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnParents, hideColumns), "Parents")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnComment, hideColumns), "Comment")
	m.adjustColumnHeader(&columnsHeader, &columnsHeaderLine, t.ShowColumn(schema.ColumnLabels, hideColumns), "Labels")

	columnsData = append(columnsData, columnsHeader, columnsHeaderLine)

	for _, c := range t.Columns {
		childRelations := []string{}
		cEncountered := map[string]bool{}
		for _, r := range c.ChildRelations {
			if _, ok := cEncountered[r.Table.Name]; ok {
				continue
			}
			// For external tables, display the name without creating a link
			if r.Table.External {
				childRelations = append(childRelations, r.Table.Name)
			} else {
				childRelations = append(childRelations, fmt.Sprintf("[%s](%s%s.md)", r.Table.Name, m.config.BaseURL, mdurl.Encode(r.Table.Name)))
			}
			cEncountered[r.Table.Name] = true
		}
		parentRelations := []string{}
		pEncountered := map[string]bool{}
		for _, r := range c.ParentRelations {
			if _, ok := pEncountered[r.ParentTable.Name]; ok {
				continue
			}
			// For external tables, display the name without creating a link
			if r.ParentTable.External {
				parentRelations = append(parentRelations, r.ParentTable.Name)
			} else {
				parentRelations = append(parentRelations, fmt.Sprintf("[%s](%s%s.md)", r.ParentTable.Name, m.config.BaseURL, mdurl.Encode(r.ParentTable.Name)))
			}
			pEncountered[r.ParentTable.Name] = true
		}

		data := []string{
			mdEscRep.Replace(c.Name),
			mdEscRep.Replace(c.Type),
			mdEscRep.Replace(c.Default.String),
			fmt.Sprintf("%v", c.Nullable),
		}
		adjustData(&data, t.ShowColumn(schema.ColumnExtraDef, hideColumns), mdEscRep.Replace(c.ExtraDef))
		adjustData(&data, t.ShowColumn(schema.ColumnOccurrences, hideColumns), fmt.Sprint(c.Occurrences.Int32))
		adjustData(&data, t.ShowColumn(schema.ColumnPercents, hideColumns), fmt.Sprintf("%.1f", c.Percents.Float64))
		adjustData(&data, t.ShowColumn(schema.ColumnChildren, hideColumns), strings.Join(childRelations, " "))
		adjustData(&data, t.ShowColumn(schema.ColumnParents, hideColumns), strings.Join(parentRelations, " "))
		adjustData(&data, t.ShowColumn(schema.ColumnComment, hideColumns), mdEscRep.Replace(c.Comment))
		adjustData(&data, t.ShowColumn(schema.ColumnLabels, hideColumns), output.LabelJoin(c.Labels))
		columnsData = append(columnsData, data)
	}

	// Viewpoints
	viewpointsData := [][]string{
		[]string{
			m.config.MergedDict.Lookup("Name"),
			m.config.MergedDict.Lookup("Definition"),
		},
		[]string{"----", "----------"},
	}

	for _, v := range t.Viewpoints {
		desc := v.Desc
		if showOnlyFirstParagraph {
			desc = output.ShowOnlyFirstParagraph(desc)
		}
		data := []string{
			fmt.Sprintf("[%s](%s.md)", v.Name, mdurl.Encode(schema.ViewpointName(v.ID, v.Index))),
			desc,
		}

		viewpointsData = append(viewpointsData, data)
	}

	// Constraints
	constraintsData := [][]string{
		[]string{
			m.config.MergedDict.Lookup("Name"),
			m.config.MergedDict.Lookup("Type"),
			m.config.MergedDict.Lookup("Definition"),
		},
		[]string{"----", "----", "----------"},
	}
	cComment := false
	for _, c := range t.Constraints {
		if c.Comment != "" {
			cComment = true
		}
	}
	if cComment {
		constraintsData[0] = append(constraintsData[0], m.config.MergedDict.Lookup("Comment"))
		constraintsData[1] = append(constraintsData[1], "-------")
	}
	for _, c := range t.Constraints {
		data := []string{
			mdEscRep.Replace(c.Name),
			mdEscRep.Replace(c.Type),
			escapeDef(c.Def),
		}
		if cComment {
			data = append(data, escapeComment(c.Comment))
		}
		constraintsData = append(constraintsData, data)
	}

	// Indexes
	indexesData := [][]string{
		[]string{
			m.config.MergedDict.Lookup("Name"),
			m.config.MergedDict.Lookup("Definition"),
		},
		[]string{"----", "----------"},
	}
	iComment := false
	for _, i := range t.Indexes {
		if i.Comment != "" {
			iComment = true
		}
	}
	if iComment {
		indexesData[0] = append(indexesData[0], m.config.MergedDict.Lookup("Comment"))
		indexesData[1] = append(indexesData[1], "-------")
	}
	for _, i := range t.Indexes {
		data := []string{
			mdEscRep.Replace(i.Name),
			escapeDef(i.Def),
		}
		if iComment {
			data = append(data, escapeComment(i.Comment))
		}
		indexesData = append(indexesData, data)
	}

	// Triggers
	triggersData := [][]string{
		{
			m.config.MergedDict.Lookup("Name"),
			m.config.MergedDict.Lookup("Definition"),
		},
		{"----", "----------"},
	}
	tComment := false
	for _, t := range t.Triggers {
		if t.Comment != "" {
			tComment = true
		}
	}
	if tComment {
		triggersData[0] = append(triggersData[0], m.config.MergedDict.Lookup("Comment"))
		triggersData[1] = append(triggersData[1], "-------")
	}
	for _, t := range t.Triggers {
		data := []string{
			mdEscRep.Replace(t.Name),
			escapeDef(t.Def),
		}
		if tComment {
			data = append(data, escapeComment(t.Comment))
		}
		triggersData = append(triggersData, data)
	}

	// Referenced Tables
	hasReferencedTableWithLabels := false
	for _, rt := range t.ReferencedTables {
		if len(rt.Labels) > 0 {
			hasReferencedTableWithLabels = true
			break
		}
	}

	referencedTables := m.tablesData(t.ReferencedTables, number, adjust, showOnlyFirstParagraph, hasReferencedTableWithLabels)

	if number {
		columnsData = m.addNumberToTable(columnsData)
		constraintsData = m.addNumberToTable(constraintsData)
		indexesData = m.addNumberToTable(indexesData)
		triggersData = m.addNumberToTable(triggersData)
		referencedTables = m.addNumberToTable(referencedTables)
	}

	if adjust {
		return map[string]interface{}{
			"Table":            t,
			"Columns":          adjustTable(columnsData),
			"Viewpoints":       adjustTable(viewpointsData),
			"Constraints":      adjustTable(constraintsData),
			"Indexes":          adjustTable(indexesData),
			"Triggers":         adjustTable(triggersData),
			"ReferencedTables": adjustTable(referencedTables),
		}
	}

	return map[string]interface{}{
		"Table":            t,
		"Columns":          columnsData,
		"Viewpoints":       viewpointsData,
		"Constraints":      constraintsData,
		"Indexes":          indexesData,
		"Triggers":         triggersData,
		"ReferencedTables": referencedTables,
	}
}

func (m *Md) makeViewpointTemplateData(v *schema.Viewpoint) (map[string]interface{}, error) {
	number := m.config.Format.Number
	adjust := m.config.Format.Adjust
	showOnlyFirstParagraph := m.config.Format.ShowOnlyFirstParagraph
	hasTableWithLabels := v.Schema.HasTableWithLabels()

	data := m.makeSchemaTemplateData(v.Schema)
	data["Name"] = v.Name
	data["Desc"] = v.Desc

	groups := []map[string]interface{}{}
	nogroup := v.Schema.Tables
	for _, g := range v.Groups {
		tables, _, err := v.Schema.SeparateTablesThatAreIncludedOrNot(&schema.FilterOption{
			Include:       g.Tables,
			IncludeLabels: g.Labels,
		})
		if err != nil {
			return nil, err
		}
		d := map[string]interface{}{
			"Name":   g.Name,
			"Desc":   g.Desc,
			"Tables": m.tablesData(tables, number, adjust, showOnlyFirstParagraph, hasTableWithLabels),
		}
		groups = append(groups, d)
		nogroup = lo.Without(nogroup, tables...)
	}
	if len(v.Groups) > 0 && len(nogroup) > 0 {
		d := map[string]interface{}{
			"Name":   "-",
			"Desc":   "",
			"Tables": m.tablesData(nogroup, number, adjust, showOnlyFirstParagraph, hasTableWithLabels),
		}
		groups = append(groups, d)
	}
	data["Groups"] = groups

	return data, nil
}

func (m *Md) adjustColumnHeader(columnsHeader *[]string, columnsHeaderLine *[]string, hasColumn bool, name string) {
	if hasColumn {
		*columnsHeader = append(*columnsHeader, m.config.MergedDict.Lookup(name))
		*columnsHeaderLine = append(*columnsHeaderLine, strings.Repeat("-", runewidth.StringWidth(m.config.MergedDict.Lookup(name))))
	}
}

func (m *Md) tablesData(tables []*schema.Table, number, adjust, showOnlyFirstParagraph, hasTableWithLabels bool) [][]string {
	data := [][]string{}
	header := []string{
		m.config.MergedDict.Lookup("Name"),
		m.config.MergedDict.Lookup("Columns"),
		m.config.MergedDict.Lookup("Comment"),
		m.config.MergedDict.Lookup("Type"),
	}
	headerLine := []string{"----", "-------", "-------", "----"}

	if hasTableWithLabels {
		header = append(header, m.config.MergedDict.Lookup("Labels"))
		headerLine = append(headerLine, "------")
	}

	data = append(data,
		header,
		headerLine,
	)

	for _, t := range tables {
		comment := t.Comment
		if showOnlyFirstParagraph {
			comment = output.ShowOnlyFirstParagraph(comment)
		}
		d := []string{
			fmt.Sprintf("[%s](%s%s.md)", t.Name, m.config.BaseURL, mdurl.Encode(t.Name)),
			fmt.Sprintf("%d", len(t.Columns)),
			mdEscRep.Replace(comment),
			t.Type,
		}
		if hasTableWithLabels {
			d = append(d, output.LabelJoin(t.Labels))
		}
		data = append(data, d)
	}

	if number {
		data = m.addNumberToTable(data)
	}

	if adjust {
		data = adjustTable(data)
	}

	return data
}

func (m *Md) functionsData(functions []*schema.Function, number, adjust, hasFunctionWithComment bool) [][]string {
	data := [][]string{}
	header := []string{
		m.config.MergedDict.Lookup("Name"),
		m.config.MergedDict.Lookup("ReturnType"),
		m.config.MergedDict.Lookup("Arguments"),
		m.config.MergedDict.Lookup("Type"),
	}
	headerLine := []string{"----", "-------", "-------", "----"}
	if hasFunctionWithComment {
		header = append(header, m.config.MergedDict.Lookup("Comment"))
		headerLine = append(headerLine, "-------")
	}
	data = append(data,
		header,
		headerLine,
	)

	for _, f := range functions {
		d := []string{
			mdEscRep.Replace(f.Name),
			mdEscRep.Replace(f.ReturnType),
			mdEscRep.Replace(f.Arguments),
			mdEscRep.Replace(f.Type),
		}
		if hasFunctionWithComment {
			d = append(d, mdEscRep.Replace(f.Comment))
		}
		data = append(data, d)
	}

	if number {
		data = m.addNumberToTable(data)
	}

	if adjust {
		data = adjustTable(data)
	}

	return data
}

func (m *Md) enumData(enums []*schema.Enum, number, adjust bool) [][]string {
	data := [][]string{}

	if len(enums) == 0 {
		return data
	}

	header := []string{
		m.config.MergedDict.Lookup("Name"),
		m.config.MergedDict.Lookup("Values"),
	}
	headerLine := []string{"----", "-------"}
	data = append(data,
		header,
		headerLine,
	)

	for _, e := range enums {
		d := []string{
			mdEscRep.Replace(e.Name),
			mdEscRep.Replace(strings.Join(e.Values, ", ")),
		}
		data = append(data, d)
	}

	if number {
		data = m.addNumberToTable(data)
	}

	if adjust {
		data = adjustTable(data)
	}

	return data
}

func (m *Md) viewpointsData(viewpoints []*schema.Viewpoint, number, adjust, showOnlyFirstParagraph bool) [][]string {
	data := [][]string{}
	header := []string{
		m.config.MergedDict.Lookup("Name"),
		m.config.MergedDict.Lookup("Description"),
	}
	headerLine := []string{"----", "-----------"}
	data = append(data,
		header,
		headerLine,
	)

	for i, v := range viewpoints {
		desc := v.Desc
		if showOnlyFirstParagraph {
			desc = output.ShowOnlyFirstParagraph(desc)
		}
		d := []string{
			fmt.Sprintf("[%s](%s%s.md)", v.Name, m.config.BaseURL, mdurl.Encode(schema.ViewpointName(v.ID, i))),
			desc,
		}
		data = append(data, d)
	}

	if number {
		data = m.addNumberToTable(data)
	}

	if adjust {
		data = adjustTable(data)
	}

	return data
}

func adjustData(data *[]string, hasData bool, value string) {
	if hasData {
		*data = append(*data, value)
	}
}

func adjustTable(data [][]string) [][]string {
	r := strings.NewReplacer("\r\n", "<br />", "\n", "<br />", "\r", "<br />")
	w := make([]int, len(data[0]))
	for i := range data {
		for j := range w {
			l := runewidth.StringWidth(r.Replace(data[i][j]))
			if l > w[j] {
				w[j] = l
			}
		}
	}
	for i := range data {
		for j := range w {
			if i == 1 {
				data[i][j] = strings.Repeat("-", w[j])
			} else {
				data[i][j] = runewidth.FillRight(r.Replace(data[i][j]), w[j])
			}
		}
	}

	return data
}

func (m *Md) addNumberToTable(data [][]string) [][]string {
	w := len(data[0])/10 + 1

	for i, r := range data {
		switch i {
		case 0:
			r = append([]string{m.config.MergedDict.Lookup("#")}, r...)
		case 1:
			r = append([]string{strings.Repeat("-", w)}, r...)
		default:
			r = append([]string{strconv.Itoa(i - 1)}, r...)
		}
		data[i] = r
	}

	return data
}

func outputExists(s *schema.Schema, path string) bool {
	// README.md
	if _, err := os.Lstat(filepath.Join(path, "README.md")); err == nil {
		return true
	}
	// tables
	for _, t := range s.Tables {
		if _, err := os.Lstat(filepath.Join(path, fmt.Sprintf("%s.md", t.Name))); err == nil {
			return true
		}
	}
	return false
}

// escapeDef escapes a definition for a table cell so that it is shown as written.
func escapeDef(def string) string {
	return escapeCell(def, true)
}

// escapeComment escapes a comment for a table cell. Backslashes are kept as is,
// because a comment may contain Markdown escapes on purpose.
func escapeComment(comment string) string {
	return escapeCell(comment, false)
}

// escapeCell escapes text for a table cell, leaving everything but pipes as is
// inside code spans. isDef tells that text is not Markdown.
//
// Leaving "<" unescaped in something GitHub does not read as a code span lets
// raw HTML through. So once a backtick may belong to a link, no more code spans
// are looked for, instead of predicting how GitHub pairs the rest.
func escapeCell(text string, isDef bool) string {
	textRep := mdEscRep
	if isDef {
		textRep = mdDefEscRep
	}
	var b strings.Builder
	start := 0
	// replace writes the pending text up to i, then s instead of text[i:next].
	replace := func(i int, s string, next int) {
		b.WriteString(textRep.Replace(text[start:i]))
		b.WriteString(s)
		start = next
	}
	findSpans := true
	// GitHub does not link inside brackets, so no URL after "[" is sure to be one.
	firstBracket := indexAnyFrom(text, 0, "[")
	for i := 0; i < len(text); {
		switch {
		case text[i] == '\\' && i+1 < len(text) && strings.IndexByte(asciiPunct, text[i+1]) >= 0:
			switch {
			case isDef:
				// The punctuation was escaped by this backslash, so keep it escaped
				// after the backslash itself is doubled.
				replace(i, `\\\`+text[i+1:i+2], i+2)
			case text[i+1] == '<' || text[i+1] == '>':
				// Escaping again would turn the backslash into a literal one and
				// let the bracket open raw HTML.
				replace(i, text[i:i+2], i+2)
			}
			i += 2
		case isDef && isAutolinkTrigger(text, i) && strings.ContainsAny(tokenAround(text, i), "\\`<>"):
			// GitHub keeps backslashes in an autolink literal, so prevent the link.
			replace(i, `\`, i)
			i++
		case !isDef && findSpans && isAutolinkTrigger(text, i):
			end := indexAnyFrom(text, i, asciiSpace+"<")
			switch {
			case !strings.Contains(text[i:end], "`"):
				i++
			case i < firstBracket && isSurelyAutolink(text, i):
				i = end
			default:
				findSpans = false
			}
		case strings.HasPrefix(text[i:], "](") && linkTailMayHoldBacktick(text[i+2:]):
			findSpans = false
			i += 2
		case text[i] == '`':
			n := backtickRunLen(text[i:])
			end := -1
			if findSpans {
				end = codeSpanEnd(text, i+n, n)
			}
			switch {
			case end >= 0:
				replace(i, mdCodeEscRep.Replace(text[i:end]), end)
				i = end
			case !findSpans && isDef:
				replace(i, strings.Repeat("\\`", n), i+n)
				i += n
			default:
				i += n
			}
		default:
			i++
		}
	}
	b.WriteString(textRep.Replace(text[start:]))
	return b.String()
}

// isAutolinkTrigger reports whether text[i] is the ":" of "://" or the "." of "www.".
func isAutolinkTrigger(text string, i int) bool {
	return strings.HasPrefix(text[i:], "://") || (text[i] == '.' && i >= 3 && strings.EqualFold(text[i-3:i], "www"))
}

// isSurelyAutolink reports whether GitHub certainly links the URL whose ":" is
// at i. It is narrower than what GitHub links on purpose.
func isSurelyAutolink(text string, i int) bool {
	// Six bytes hold the longest scheme and the character before it, so "^" in
	// mdURLSchemeRe cannot match at a cut that is not the start of text.
	return mdURLSchemeRe.MatchString(text[max(0, i-len(" https")):i]) && mdURLHostRe.MatchString(text[i:])
}

// linkTailMayHoldBacktick reports whether the text following "](" may be a link
// destination or title that contains a backtick.
func linkTailMayHoldBacktick(tail string) bool {
	for i := 0; i < len(tail); i++ {
		switch tail[i] {
		case '\\':
			i++
		case ')':
			return false
		case '`', '"', '\'', '(':
			return true
		}
	}
	return false
}

// tokenAround returns the run of non-space characters that contains text[i].
func tokenAround(text string, i int) string {
	start := strings.LastIndexAny(text[:i], asciiSpace) + 1
	return text[start:indexAnyFrom(text, i, asciiSpace)]
}

// indexAnyFrom returns the index of the first of chars at or after from, or
// len(text) if there is none.
func indexAnyFrom(text string, from int, chars string) int {
	if n := strings.IndexAny(text[from:], chars); n >= 0 {
		return from + n
	}
	return len(text)
}

// codeSpanEnd returns the index just after the first run of exactly n backticks
// at or after from, or -1 if there is none.
func codeSpanEnd(text string, from, n int) int {
	for i := from; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		l := backtickRunLen(text[i:])
		i += l
		if l == n {
			return i
		}
	}
	return -1
}

func backtickRunLen(text string) int {
	return len(text) - len(strings.TrimLeft(text, "`"))
}
