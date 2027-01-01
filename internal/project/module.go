package project

import (
	"regexp"
	"strings"
)

var moduleEntry = regexp.MustCompile(`^export[ \t]+(function[ \t]+([a-zA-Z_$][0-9a-zA-Z_$]{0,63})[ \t]*\()`)

// ModuleEntry recognizes only the first declaration of a standalone
// named export. Never rewrite a repository file or infer an import graph.
// The protected guest must still parse and check the entire declaration.
func ModuleEntry(text, name string) (string, bool) {
	entry := strings.TrimLeft(text, " \t\r\n")
	fields := moduleEntry.FindStringSubmatchIndex(entry)
	if fields == nil || entry[fields[4]:fields[5]] != name {
		return text, false
	}
	return entry[fields[2]:], true
}
