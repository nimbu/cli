package apps

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// IgnoreFileName is the file in an app's dir that excludes files from a push.
// It uses .gitignore syntax with paths relative to the app dir, as it did in
// the TypeScript toolbelt.
const IgnoreFileName = ".nimbuignore"

type ignoreRule struct {
	re      *regexp.Regexp
	negate  bool
	dirOnly bool
}

// ignoreRules is a parsed .nimbuignore. The last matching rule wins.
type ignoreRules []ignoreRule

// loadIgnoreRules reads dir/.nimbuignore; a missing file ignores nothing.
func loadIgnoreRules(dir string) (ignoreRules, error) {
	data, err := os.ReadFile(filepath.Join(dir, IgnoreFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseIgnoreRules(string(data))
}

func parseIgnoreRules(text string) (ignoreRules, error) {
	var rules ignoreRules
	for _, line := range strings.Split(text, "\n") {
		line = trimIgnoreLine(strings.TrimSuffix(line, "\r"))
		if line == "" || line[0] == '#' {
			continue
		}
		var rule ignoreRule
		if line[0] == '!' {
			rule.negate = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			rule.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		// A slash at the start or in the middle anchors the pattern to the
		// app dir; otherwise it matches a name at any depth.
		anchored := strings.Contains(line, "/")
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			continue
		}
		re, err := regexp.Compile(ignorePatternToRegexp(line, anchored))
		if err != nil {
			return nil, err
		}
		rule.re = re
		rules = append(rules, rule)
	}
	return rules, nil
}

// trimIgnoreLine drops trailing spaces unless they are escaped with a backslash.
func trimIgnoreLine(line string) string {
	end := len(line)
	for end > 0 && line[end-1] == ' ' {
		if end > 1 && line[end-2] == '\\' {
			break
		}
		end--
	}
	return line[:end]
}

func ignorePatternToRegexp(pattern string, anchored bool) string {
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*' &&
			(i == 0 || pattern[i-1] == '/') && (i+2 == len(pattern) || pattern[i+2] == '/'):
			if i+2 == len(pattern) {
				b.WriteString(".*") // trailing "/**": everything inside
				i++
			} else {
				b.WriteString("(?:.*/)?") // leading "**/" or "/**/": zero or more dirs
				i += 2
			}
		case c == '*':
			for i+1 < len(pattern) && pattern[i+1] == '*' {
				i++ // other runs of asterisks act like a single one
			}
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			class, end, ok := ignoreClass(pattern, i)
			if !ok {
				b.WriteString(`\[`)
				continue
			}
			b.WriteString(class)
			i = end
		case c == '\\' && i+1 < len(pattern):
			i++
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	return b.String()
}

// ignoreClass translates the bracket expression starting at start into a
// regexp class that never matches "/", returning the index of its closing
// bracket. ok is false when the bracket is not closed.
func ignoreClass(pattern string, start int) (string, int, bool) {
	var b strings.Builder
	b.WriteString("[")
	i := start + 1
	if i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^') {
		b.WriteString("^/")
		i++
	}
	for first := true; i < len(pattern); first = false {
		c := pattern[i]
		switch {
		case c == ']' && !first:
			b.WriteString("]")
			return b.String(), i, true
		case c == '\\' && i+1 < len(pattern):
			i++
			if isIdentByte(pattern[i]) {
				b.WriteByte(pattern[i])
			} else {
				b.WriteString(`\` + pattern[i:i+1])
			}
		case c == '\\' || c == '[' || c == ']' || c == '^':
			b.WriteString(`\` + string(c))
		default:
			b.WriteByte(c)
		}
		i++
	}
	return "", 0, false
}

// Match reports whether rel, a slash-separated path relative to the app dir,
// is ignored. Callers skip ignored directories, so files under them stay
// excluded even when a later rule negates them, as in git.
func (r ignoreRules) Match(rel string, isDir bool) bool {
	ignored := false
	for _, rule := range r {
		if rule.dirOnly && !isDir {
			continue
		}
		if rule.re.MatchString(rel) {
			ignored = !rule.negate
		}
	}
	return ignored
}
