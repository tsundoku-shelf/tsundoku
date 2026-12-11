// Package logsafe makes user-controlled values safe to write into log lines.
package logsafe

import "strings"

var replacer = strings.NewReplacer("\r", " ", "\n", " ")

// String replaces carriage returns and line feeds, so a value cannot forge extra log lines.
func String(s string) string { return replacer.Replace(s) }
