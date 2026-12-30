package desktop

import (
	"regexp"
	"strconv"
	"strings"
)

var templateArg = regexp.MustCompile(`\$\$|\$ARGUMENTS\b|\$@|\$[1-9][0-9]*|\$\{@:[1-9][0-9]*(:[0-9]+)?\}`)

func applyTemplate(body, draft string) string {
	args := strings.Fields(draft)
	used := false
	expanded := templateArg.ReplaceAllStringFunc(body, func(token string) string {
		if token == "$$" {
			return "$"
		}
		used = true
		if token == "$ARGUMENTS" || token == "$@" {
			return draft
		}
		if token[1] == '{' {
			start, count, limit := strings.Cut(token[4:len(token)-1], ":")
			i, _ := strconv.Atoi(start)
			if i > len(args) {
				return ""
			}
			tail := args[i-1:]
			if limit {
				n, _ := strconv.Atoi(count)
				tail = tail[:min(n, len(tail))]
			}
			return strings.Join(tail, " ")
		}
		i, _ := strconv.Atoi(token[1:])
		if i > len(args) {
			return ""
		}
		return args[i-1]
	})
	if !used && draft != "" {
		expanded += "\n\n" + draft
	}
	return expanded
}
