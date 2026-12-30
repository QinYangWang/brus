package durable

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf8"
)

func parseRecallTerms(q string) ([]string, error) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(q)))
	if len(fields) == 0 {
		return nil, errors.New("query required")
	}
	seen := make(map[string]bool, len(fields))
	var terms []string
	for _, f := range fields {
		if !seen[f] {
			seen[f] = true
			terms = append(terms, f)
		}
	}
	if len(terms) > 8 {
		terms = terms[:8]
	}
	return terms, nil
}

func recallSnippet(text string, terms []string) string {
	if text == "" || len(terms) == 0 {
		return text
	}
	lower := strings.ToLower(text)
	const windowBytes = 1000
	var anchors []int
	for _, term := range terms {
		if term == "" {
			continue
		}
		pos := 0
		for n := 0; n < 20 && pos < len(lower); n++ {
			idx := strings.Index(lower[pos:], term)
			if idx < 0 {
				break
			}
			anchors = append(anchors, pos+idx)
			pos += idx + len(term)
		}
	}
	if len(anchors) == 0 {
		return clipText(text, windowBytes)
	}
	sort.Ints(anchors)
	bestLo, bestHi, bestScore := 0, 0, -1
	for _, a := range anchors {
		lo := max(0, min(a-200, len(text)-windowBytes))
		hi := min(len(text), lo+windowBytes)
		for lo < hi && lo < len(text) && !utf8.RuneStart(text[lo]) {
			lo++
		}
		seg := lower[lo:hi]
		covered := 0
		minPos, maxEnd := len(text), 0
		for _, term := range terms {
			idx := strings.Index(seg, term)
			if idx >= 0 {
				covered++
				p := lo + idx
				if p < minPos {
					minPos = p
				}
				if p+len(term) > maxEnd {
					maxEnd = p + len(term)
				}
			}
		}
		score := covered*10000 - (maxEnd - minPos)
		if score > bestScore {
			bestScore = score
			bestLo, bestHi = lo, hi
		}
	}
	for bestHi < len(text) && !utf8.RuneStart(text[bestHi]) {
		bestHi++
	}
	return strings.TrimSpace(text[bestLo:bestHi])
}
