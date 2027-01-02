package md

import (
	"bytes"
	"testing"

	"github.com/k1LoW/tbls/config"
	"github.com/k1LoW/tbls/schema"
)

func TestEscapeDef(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"no special character", "PRIMARY KEY (id)", "PRIMARY KEY (id)"},
		{"backslash before pipe", `x ~ '\|'`, `x ~ '\\\|'`},
		{"backslash before other characters", `x ~ '^\d+\.\<a\>$'`, `x ~ '^\\d+\\\.\\\<a\\\>$'`},
		{"consecutive backslashes", `a\\b`, `a\\\\b`},
		{"trailing backslash", `end\`, `end\\`},
		{"code span keeps backslash", "CHECK (`a\\b` <> '\\|')", "CHECK (`a\\b` \\<\\> '\\\\\\|')"},
		{"escaped backtick does not open a code span", "a \\`x<y` z>w", "a \\\\\\`x\\<y` z\\>w"},
		{"escaped underscore", `'\_tmp\_%'`, `'\\\_tmp\\\_%'`},
		{"escaped asterisk", `'^\*a\*$'`, `'^\\\*a\\\*$'`},
		{"escaped bracket", `'\[a](b)'`, `'\\\[a](b)'`},
		{"escaped tilde", `'\~a\~'`, `'\\\~a\\\~'`},
		{"escaped backticks", "'\\`<\\`'", "'\\\\\\`\\<\\\\\\`'"},
		{"backslashes in a URL", `'^https://example\.com/\d+$'`, `'^https\://example\\\.com/\\d+$'`},
		{"backslashes in a www URL", `'www.example.com/\d+'`, `'www\.example.com/\\d+'`},
		{"backtick in a URL", "https://example.com/users/`<id>`", "https\\://example.com/users/`<id>`"},
		{"URL without special characters", "'https://example.com/a'", "'https://example.com/a'"},
		{"backtick in a link title", "[a](/x \"`\") <b>B</b>` end", "[a](/x \"\\`\") \\<b\\>B\\</b\\>\\` end"},
		{"unclosed backtick", "lone ` a\\b <c>", "lone ` a\\\\b \\<c\\>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeDef(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEscapeComment(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"outside code span", "a | <b>", `a \| \<b\>`},
		{"code span", "use `a < b` or `x|y` not <z>", "use `a < b` or `x\\|y` not \\<z\\>"},
		{"double backtick code span", "`` a`<b>|c ``", "`` a`<b>\\|c ``"},
		{"backslash and pipe in code span", "`a\\|b`", "`a\\\\|b`"},
		{"escaped backtick does not open a code span", "a \\`x<y` z>w", "a \\`x\\<y` z\\>w"},
		{"unclosed backtick", "lone ` <c>", "lone ` \\<c\\>"},
		{"backticks of different length", "``a<b`", "``a\\<b`"},
		{"backslash is kept", `\*not emphasis\*`, `\*not emphasis\*`},
		{"backtick in a URL", "GET https://example.com/`<b>`x y", "GET https://example.com/`\\<b\\>`x y"},
		{"code span after a URL with a backtick", "<https://example.com/`a> `<b>`", "\\<https://example.com/`a\\> `<b>`"},
		{"backtick in a www URL", "see www.example.com/`<id>`", "see www.example.com/`\\<id\\>`"},
		{"backtick in a URL inside a bracket", "[https://example.com/`a> `<b>`", "[https://example.com/`a\\> `\\<b\\>`"},
		{"backtick in a link title", "[a](/x \"`\") <b>B</b>` end", "[a](/x \"`\") \\<b\\>B\\</b\\>` end"},
		{"code span after a link", "[a](/x) `<b>`", "[a](/x) `<b>`"},
		{"escaped angle brackets are kept", `\<b t=y\>z`, `\<b t=y\>z`},
		{"escaped angle bracket before a code span", "\\<span title=\"`\">x\\</span>`", "\\<span title=\"`\">x\\</span>`"},
		{"scheme glued to a word is not a link", "see xhttps://example.com/`a> `<b>`", "see xhttps://example.com/`a\\> `\\<b\\>`"},
		{"multibyte text", "条件 `a < b` は <必須>", "条件 `a < b` は \\<必須\\>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := escapeComment(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOutputTableEscapeBackslashAndCodeSpan(t *testing.T) {
	const (
		def     = `x ~ '\|'`
		comment = "use `a < b` not <z>"
	)
	tbl := &schema.Table{
		Name:        "users",
		Columns:     []*schema.Column{{Name: "x", Type: "text"}},
		Constraints: []*schema.Constraint{{Name: "x_check", Type: "CHECK", Def: def, Comment: comment}},
		Indexes:     []*schema.Index{{Name: "x_idx", Def: def, Comment: comment}},
		Triggers:    []*schema.Trigger{{Name: "x_trg", Def: def, Comment: comment}},
	}
	s := &schema.Schema{Name: "s", Tables: []*schema.Table{tbl}}
	if err := s.Repair(); err != nil {
		t.Fatal(err)
	}
	c, err := config.New()
	if err != nil {
		t.Fatal(err)
	}
	c.ER.Skip = true

	buf := new(bytes.Buffer)
	if err := New(c).OutputTable(buf, tbl); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	tests := []struct {
		section string
		header  string
		prefix  string
		want    string
	}{
		{
			section: "constraint",
			header:  "| Name | Type | Definition | Comment |",
			prefix:  "| x_check ",
			want:    "| x_check | CHECK | x ~ '\\\\\\|' | use `a < b` not \\<z\\> |",
		},
		{
			section: "index",
			header:  "| Name | Definition | Comment |",
			prefix:  "| x_idx ",
			want:    "| x_idx | x ~ '\\\\\\|' | use `a < b` not \\<z\\> |",
		},
		{
			section: "trigger",
			header:  "| Name | Definition | Comment |",
			prefix:  "| x_trg ",
			want:    "| x_trg | x ~ '\\\\\\|' | use `a < b` not \\<z\\> |",
		},
	}
	for _, tt := range tests {
		t.Run(tt.section, func(t *testing.T) {
			assertGFMRow(t, out, tt.header, tt.prefix, tt.want)
		})
	}
}
