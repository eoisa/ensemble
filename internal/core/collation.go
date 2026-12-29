package core

import "strings"

// Only trusted SQL templates and fixed identifiers are substituted.
// All search text is passed separately as a query parameter.
func (t *Tx) forumSQL(template string) string {
	const marker = `COLLATE pg_catalog."unicode"`
	switch t.textMode {
	case 3:
		return template
	case 2:
		return strings.ReplaceAll(template, marker, `COLLATE pg_catalog."pg_unicode_fast"`)
	case 1:
		return strings.ReplaceAll(template, marker, `COLLATE pg_catalog."pg_c_utf8"`)
	default:
		return strings.ReplaceAll(template, marker, "")
	}
}
