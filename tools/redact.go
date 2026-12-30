package tools

import "regexp"

var secretTokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{16,}`),
	regexp.MustCompile(`(?i)(token|password|secret|api[_-]?key)\s*[:=]\s*[^\s"']+`),
}

func redactSecrets(s string) string {
	out := s
	for _, re := range secretTokenPatterns {
		out = re.ReplaceAllString(out, "[REDACTED]")
	}
	return out
}
