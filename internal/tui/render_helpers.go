package tui

import (
	"regexp"
	"strings"
)

const targetRegexFilterPrefix = "re:"

type targetFilterMode uint8

const (
	targetFilterModeFuzzy targetFilterMode = iota
	targetFilterModeExact
	targetFilterModeRegex
)

type filterMatchRange struct {
	start int
	end   int
}

type targetFilter struct {
	mode  targetFilterMode
	query string
	regex *regexp.Regexp
	err   error
}

func containsFold(value string, query string) bool {
	return indexFold(value, query) >= 0
}

func indexFold(value string, query string) int {
	if query == "" {
		return 0
	}
	return strings.Index(strings.ToLower(value), strings.ToLower(query))
}

func filterQuery(query string) (string, bool) {
	if strings.HasPrefix(query, "'") {
		return strings.TrimPrefix(query, "'"), true
	}
	return query, false
}

func filterMatches(value string, query string) bool {
	query, exact := filterQuery(query)
	if query == "" {
		return true
	}
	if containsFold(value, query) {
		return true
	}
	return !exact && len(fuzzyIndexesFold(value, query)) > 0
}

func parseTargetFilter(query string) targetFilter {
	if strings.HasPrefix(query, targetRegexFilterPrefix) {
		pattern := strings.TrimPrefix(query, targetRegexFilterPrefix)
		filter := targetFilter{mode: targetFilterModeRegex, query: pattern}
		if pattern != "" {
			filter.regex, filter.err = regexp.Compile(pattern)
		}
		return filter
	}
	query, exact := filterQuery(query)
	mode := targetFilterModeFuzzy
	if exact {
		mode = targetFilterModeExact
	}
	return targetFilter{mode: mode, query: query}
}

func (f targetFilter) active() bool {
	return f.query != "" || f.mode == targetFilterModeExact
}

func (f targetFilter) matches(value string) bool {
	if !f.active() {
		return true
	}
	if f.err != nil {
		return false
	}
	if f.mode == targetFilterModeRegex {
		return f.regex.MatchString(value)
	}
	if containsFold(value, f.query) {
		return true
	}
	return f.mode == targetFilterModeFuzzy && len(fuzzyIndexesFold(value, f.query)) > 0
}

func (f targetFilter) matchRanges(value string) []filterMatchRange {
	if !f.active() || f.err != nil || f.mode != targetFilterModeRegex {
		return nil
	}
	indexes := f.regex.FindAllStringIndex(value, -1)
	ranges := make([]filterMatchRange, 0, len(indexes))
	for _, index := range indexes {
		if index[0] == index[1] {
			continue
		}
		ranges = append(ranges, filterMatchRange{start: index[0], end: index[1]})
	}
	return ranges
}

func (f targetFilter) modeLabel() string {
	switch f.mode {
	case targetFilterModeExact:
		return "exact"
	case targetFilterModeRegex:
		return "regex"
	default:
		return "fuzzy"
	}
}

func fuzzyIndexesFold(value string, query string) []int {
	if query == "" {
		return nil
	}
	valueRunes := []rune(strings.ToLower(value))
	queryRunes := []rune(strings.ToLower(query))
	byteIndexes := make([]int, 0, len(valueRunes))
	for index := range value {
		byteIndexes = append(byteIndexes, index)
	}
	matches := make([]int, 0, len(queryRunes))
	queryPos := 0
	for valuePos, valueRune := range valueRunes {
		if queryPos >= len(queryRunes) {
			break
		}
		if valueRune == queryRunes[queryPos] {
			matches = append(matches, byteIndexes[valuePos])
			queryPos++
		}
	}
	if queryPos != len(queryRunes) {
		return nil
	}
	return matches
}

func ternary(condition bool, yes string, no string) string {
	if condition {
		return yes
	}
	return no
}

func trimLastWord(value string) string {
	value = strings.TrimRight(value, " ")
	index := strings.LastIndex(value, " ")
	if index < 0 {
		return ""
	}
	return strings.TrimRight(value[:index], " ")
}
