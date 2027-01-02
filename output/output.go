package output

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/k1LoW/tbls/dict"
	"github.com/k1LoW/tbls/schema"
	"gitlab.com/golang-commonmark/mdurl"
)

// Output is interface for output.
type Output interface {
	OutputSchema(wr io.Writer, s *schema.Schema) error
	OutputTable(wr io.Writer, s *schema.Table) error
}

var escapeMermaidRe = regexp.MustCompile(`[^a-zA-Z0-9_\-]`)

// The attribute patterns follow the grammar of Mermaid 11.17.2 and 13.0.0.
// Mermaid 11.4.1 also does not accept non-ASCII characters, ".", ",", or "*" after the first character.
// It splits a name at "*" or a Unicode space, so such a name can show up as wrong columns without an error.
// They are kept because replacing them would make names such as 商品名 unreadable.
var (
	// Characters Mermaid does not accept in an attribute name.
	escapeMermaidNameRe = regexp.MustCompile(`[^a-zA-Z0-9_\-\[\]\(\)\*.,\x{00B5}\x{00C0}-\x{10FFFF}]`)
	// Mermaid skips leading Unicode spaces and reads what follows them as the start of the name.
	mermaidLeadingSpaceRe = regexp.MustCompile(`^[\p{Z}\x{FEFF}]+`)
	// An empty name, or a start Mermaid does not accept (a disallowed first character, or a word it reads as a key, which is PK, FK or UK).
	mermaidNamePrefixRe = regexp.MustCompile(`(?i)^(?:$|[^a-zA-Z_\*\x{00C0}-\x{10FFFF}]|(?:pk|fk|uk)\b)`)
	// Characters that Mermaid 11.4.1, 11.17.2 and 13.0.0 do not accept in a quoted entity name.
	// U+0008 and U+000B are rejected too, but are left out because SVG has no valid character reference for them.
	// "#", U+00B6 and U+FB02 are accepted, but are escaped so that a name cannot be read as an entity code.
	// Mermaid uses the last two in the placeholders it puts in place of entity codes.
	escapeMermaidTableRe = regexp.MustCompile(`["#%\\\r\n\x{00B6}\x{FB02}]`)
	// ":" is escaped too in a name that gets an entity code. Before parsing, Mermaid drops the last ";"
	// of a line that matches "style.*:\S*#.*;" or "classDef.*:\S*#.*;", which breaks the code.
	escapeMermaidTableColonRe = regexp.MustCompile(`["#%:\\\r\n\x{00B6}\x{FB02}]`)
	// Mermaid 11.17.2 and 13.0.0 read "direction" followed by TB, BT, RL or LR as a direction statement,
	// even inside quotes, and drop the rest of the line.
	mermaidDirectionRe = regexp.MustCompile(`(?i)(direction)([\s\v\p{Z}\x{FEFF}])([\s\v\p{Z}\x{FEFF}]*(?:TB|BT|RL|LR))`)
)

func escapeMermaidName(name string) string {
	name = escapeMermaidNameRe.ReplaceAllString(name, "_")
	name = mermaidLeadingSpaceRe.ReplaceAllString(name, "_")
	if mermaidNamePrefixRe.MatchString(name) {
		return "_" + name
	}
	return name
}

// Entity codes are used instead of "_" because Mermaid merges entities that have the same name.
func escapeMermaidTable(name string) string {
	if !escapeMermaidTableRe.MatchString(name) && !mermaidDirectionRe.MatchString(name) {
		return name
	}
	name = escapeMermaidTableColonRe.ReplaceAllStringFunc(name, mermaidEntityCode)
	return escapeMermaidDirection(name)
}

// The space after "direction" is written as an entity code, which is displayed as the space itself.
// ":" is written as one too in a text that has "#", for the same reason as escapeMermaidTableColonRe.
// A definition can have "#" without a direction statement, because double quotes in it are written as "#quot;".
func escapeMermaidDirection(text string) string {
	text = mermaidDirectionRe.ReplaceAllStringFunc(text, func(s string) string {
		m := mermaidDirectionRe.FindStringSubmatch(s)
		return m[1] + mermaidEntityCode(m[2]) + m[3]
	})
	if !strings.Contains(text, "#") {
		return text
	}
	return strings.ReplaceAll(text, ":", mermaidEntityCode(":"))
}

// mermaidEntityCode returns the entity code of the first character of c.
func mermaidEntityCode(c string) string {
	r, _ := utf8.DecodeRuneInString(c)
	return fmt.Sprintf("#%d;", r)
}

func Funcs(d *dict.Dict) map[string]interface{} {
	return template.FuncMap{
		"nl2br": func(text string) string {
			r := strings.NewReplacer("\r\n", "<br />", "\n", "<br />", "\r", "<br />")
			return r.Replace(text)
		},
		"nl2br_slash": func(text string) string {
			r := strings.NewReplacer("\r\n", "<br />", "\n", "<br />", "\r", "<br />")
			return r.Replace(text)
		},
		"nl2mdnl": func(text string) string {
			r := strings.NewReplacer("\r\n", "  \n", "\n", "  \n", "\r", "  \n")
			return r.Replace(text)
		},
		"nl2space": func(text string) string {
			r := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
			return r.Replace(text)
		},
		"escape_nl": func(text string) string {
			r := strings.NewReplacer("\r\n", "\\n", "\n", "\\n", "\r", "\\n")
			return r.Replace(text)
		},
		"escape_double_quote": func(text string) string {
			return strings.ReplaceAll(text, "\"", "#quot;")
		},
		"show_only_first_paragraph": ShowOnlyFirstParagraph,
		"lookup": func(text string) string {
			return d.Lookup(text)
		},
		"label_join": LabelJoin,
		"escape": func(text string) string {
			return mdurl.Encode(text)
		},
		"escape_mermaid": func(text string) string {
			return escapeMermaidRe.ReplaceAllString(text, "_")
		},
		"escape_mermaid_name":      escapeMermaidName,
		"escape_mermaid_table":     escapeMermaidTable,
		"escape_mermaid_direction": escapeMermaidDirection,
		"lcardi": func(c schema.Cardinality) string {
			switch c {
			case schema.ZeroOrOne:
				return "|o"
			case schema.ExactlyOne:
				return "||"
			case schema.ZeroOrMore:
				return "}o"
			case schema.OneOrMore:
				return "}|"
			default:
				return "}"
			}
		},
		"rcardi": func(c schema.Cardinality) string {
			switch c {
			case schema.ZeroOrOne:
				return "o|"
			case schema.ExactlyOne:
				return "||"
			case schema.ZeroOrMore:
				return "o{"
			case schema.OneOrMore:
				return "|{"
			default:
				return ""
			}
		},
	}
}

func ShowOnlyFirstParagraph(text string) string {
	if strings.Contains(text, "\r\n\r\n") {
		splitted := strings.SplitN(text, "\r\n\r\n", 2)
		return splitted[0]
	}
	if strings.Contains(text, "\r\r") {
		splitted := strings.SplitN(text, "\r\r", 2)
		return splitted[0]
	}
	splitted := strings.SplitN(text, "\n\n", 2)
	return splitted[0]
}

func LabelJoin(labels schema.Labels) string {
	if len(labels) == 0 {
		return ""
	}
	m := []string{}
	for _, l := range labels {
		m = append(m, l.Name)
	}
	return fmt.Sprintf("`%s`", strings.Join(m, "` `"))
}
