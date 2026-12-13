package telemetry

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The scrubber turns an error into its *shape*: payroll identifiers (CIN,
// CNSS, RIB), amounts, long numbers, e-mails, quoted values, PostgreSQL
// DETAIL lines, file paths, user and machine names and capitalised words
// (which may be people or company names) are replaced by placeholders.
// telemetry/src/scrub.ts in the Worker applies the same rules again.

var (
	reEmail       = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reURLQuery    = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s?#'"]*)[?#][^\s'"]*`)
	reWinPath     = regexp.MustCompile(`\b[A-Za-z]:\\(?:[^\\\s'"<>|:*?]+\\)*[^\\\s'"<>|:*?]*`)
	reUnixPath    = regexp.MustCompile(`/(?:[^\s/'"()<>:]+/)+[^\s/'"()<>:]*`)
	reQuoted      = regexp.MustCompile(`'[^'\n]*'|"[^"\n]*"|«[^»\n]*»|“[^”\n]*”|‘[^’\n]*’` + "|`[^`\n]*`")
	reKeyValue    = regexp.MustCompile(`=\([^()\n]*\)`)
	reParens      = regexp.MustCompile(`\(([^()\n]*)\)`)
	reSQLState    = regexp.MustCompile(`^SQLSTATE [0-9A-Z]{5}$`)
	reSQLStateAny = regexp.MustCompile(`SQLSTATE ([0-9A-Z]{5})\b`)
	reSQLStateOut = regexp.MustCompile(`SQLSTATE (?:<num>|<cin>|<MOT>|<montant>|[0-9A-Z]{5}\b)`)
	reRIB         = regexp.MustCompile(`\b\d(?:[ \x{a0}]?\d){23}\b`)
	reCIN         = regexp.MustCompile(`\b[A-Za-z]{1,2}\d{3,7}\b`)
	reFourDig     = regexp.MustCompile(`\d{4}`)
	reGrouped     = regexp.MustCompile(`\d{1,3}(?:[ \x{a0}.]\d{3})+(?:[.,]\d{1,2})?\b`)
	reDecimal     = regexp.MustCompile(`\d+[.,]\d{1,2}\b`)
	reLongNum     = regexp.MustCompile(`\d{4,}`)
	reWord        = regexp.MustCompile(`[A-Za-zÀ-ÖØ-öø-ÿ][A-Za-zÀ-ÖØ-öø-ÿ'’-]*`)
	reSpaces      = regexp.MustCompile(`\s+`)
	reDropLine    = regexp.MustCompile(`(?i)^\s*(DETAIL|HINT|WHERE|CONTEXT|STATEMENT|PARAMS?|ARGS?)\b\s*:`)
	reLower       = regexp.MustCompile(`[a-z][A-Z]`)
	// Words in non-Latin scripts (Arabic, Tifinagh…) are names or free text.
	reNonLatin = regexp.MustCompile(`[\p{Arabic}\p{Tifinagh}\p{Hebrew}\p{Cyrillic}\p{Greek}\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}\p{Thai}\p{Devanagari}\p{Armenian}\p{Georgian}]+`)
	// Any amount followed by a currency, even short (« prime 850 MAD »).
	reCurrency = regexp.MustCompile(`(?i)(?:\d{1,3}(?:[ \x{a0}.]\d{3})+|\d+)(?:[.,]\d{1,2})?\s?(?:MAD|DHS?|dirhams?|EUR|USD)\b|(?:\d{1,3}(?:[ \x{a0}.]\d{3})+|\d+)(?:[.,]\d{1,2})?\s?[€$]`)
)

var keepCapitalised = toSet("A An The No Not Cannot Can Could Failed Failure Invalid Error Errors Unexpected Unable Uncaught Maximum Minified " +
	"Network Load Loading Script Permission Access Object Undefined Null Request Response Server Timeout Context " +
	"Le La Les Un Une Des Du De Aucun Aucune Impossible Erreur Échec Connexion Base Mise Fichier Dossier Accès Délai " +
	"Service Opération Données Requête Paie Paramètres Sauvegarde Restauration Export Import Mot Session Utilisateur")

var keepUpper = toSet("SQLSTATE ERROR FATAL PANIC HTTP HTTPS JSON SQL PDF CNSS AMO IR CSV XML EOF TLS DNS URL ID UTF API GET POST PUT DELETE OK NULL TCP UDP IO OS EACCES ENOENT EPERM ENOSPC")

func toSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

// Scrubber also removes machine-specific secrets (user name, home folder,
// host name) wherever they appear.
type Scrubber struct {
	Secrets []string
}

// RelativePath maps an absolute path to its module-relative form
// (paie-maroc/…, module@version/…, Go standard library) or <path>/basename.
func RelativePath(path string) string {
	unix := strings.ReplaceAll(path, `\`, "/")
	for _, marker := range []string{"/paie-maroc/", "/pkg/mod/", "/src/"} {
		if at := strings.LastIndex(unix, marker); at >= 0 {
			prefix := ""
			if marker == "/paie-maroc/" {
				prefix = "paie-maroc/"
			}
			return prefix + unix[at+len(marker):]
		}
	}
	parts := strings.Split(strings.Trim(unix, "/"), "/")
	if base := parts[len(parts)-1]; base != "" {
		return "<path>/" + base
	}
	return "<path>"
}

func (s Scrubber) secrets(text string) string {
	for _, secret := range s.Secrets {
		if len(secret) >= 3 {
			text = replaceFold(text, secret, "<user>")
		}
	}
	return text
}

func replaceFold(text, old, repl string) string {
	lower, needle := strings.ToLower(text), strings.ToLower(old)
	if len(lower) != len(text) || !strings.Contains(lower, needle) {
		return strings.ReplaceAll(text, old, repl)
	}
	var b strings.Builder
	for {
		at := strings.Index(lower, needle)
		if at < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:at])
		b.WriteString(repl)
		text, lower = text[at+len(old):], lower[at+len(old):]
	}
}

// replaceUnlessAfter replaces matches not preceded by a digit, '.' or ','
// (RE2 has no look-behind): keeps the tail of version numbers intact.
func replaceUnlessAfter(re *regexp.Regexp, text, repl string, nextDigitBlocks bool) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(text, -1) {
		if m[0] > 0 && strings.ContainsRune("0123456789.,", rune(text[m[0]-1])) {
			continue
		}
		if nextDigitBlocks && m[1] < len(text) {
			next := text[m[1]:]
			if next[0] >= '0' && next[0] <= '9' || (len(next) > 1 && (next[0] == '.' || next[0] == ',') && next[1] >= '0' && next[1] <= '9') {
				continue
			}
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(repl)
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

func scrubWords(text string) string {
	idx := reWord.FindAllStringIndex(text, -1)
	var b strings.Builder
	last := 0
	for _, m := range idx {
		word := text[m[0]:m[1]]
		before, after := byte(0), byte(0)
		if m[0] > 0 {
			before = text[m[0]-1]
		}
		if m[1] < len(text) {
			after = text[m[1]]
		}
		repl := word
		switch {
		case before == '<' || before == '_' || after == '_' || (before == '.' && codeQualifier(text, m[0]-1)):
		case isAllUpper(word):
			if utf8.RuneCountInString(word) >= 2 && !keepUpper[word] {
				repl = "<MOT>"
			}
		case startsUpper(word):
			if !keepCapitalised[word] && !reLower.MatchString(word) && !strings.HasSuffix(word, "Error") && !strings.HasSuffix(word, "Exception") {
				repl = "<Nom>"
			}
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(repl)
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

// codeQualifier reports whether the '.' at dot follows a code qualifier: a
// lower-case package or variable name (errors.New, pq.Error) or a closing
// bracket ((*App).Run). « Karim.Benali » is not one.
func codeQualifier(text string, dot int) bool {
	if dot == 0 {
		return false
	}
	prev := text[dot-1]
	if prev == ')' || prev == ']' {
		return true
	}
	start := dot
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '/') {
			break
		}
		start -= size
	}
	first, _ := utf8.DecodeRuneInString(text[start:dot])
	return start < dot && unicode.IsLower(first)
}

func isAllUpper(word string) bool {
	for _, r := range word {
		if !unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

func startsUpper(word string) bool {
	r, _ := utf8.DecodeRuneInString(word)
	return unicode.IsUpper(r)
}

// Message scrubs a free-form error message and caps it to max runes.
func (s Scrubber) Message(input string, max int) string {
	lines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !reDropLine.MatchString(line) {
			kept = append(kept, line)
		}
	}
	text := strings.Join(kept, " ")
	codes := reSQLStateAny.FindAllStringSubmatch(text, -1)
	text = reEmail.ReplaceAllString(text, "<email>")
	text = reURLQuery.ReplaceAllString(text, "$1?<q>")
	text = reWinPath.ReplaceAllStringFunc(text, RelativePath)
	text = replacePaths(text)
	text = s.secrets(text)
	text = reKeyValue.ReplaceAllString(text, "=(…)")
	text = reQuoted.ReplaceAllStringFunc(text, func(q string) string {
		first, _ := utf8.DecodeRuneInString(q)
		last, _ := utf8.DecodeLastRuneInString(q)
		return string(first) + "…" + string(last)
	})
	text = reParens.ReplaceAllStringFunc(text, func(all string) string {
		inner := all[1 : len(all)-1]
		if inner == "" || inner == "…" || reSQLState.MatchString(inner) {
			return all
		}
		return "(…)"
	})
	text = reNonLatin.ReplaceAllString(text, "<Nom>")
	text = reRIB.ReplaceAllString(text, "<rib>")
	text = reCIN.ReplaceAllStringFunc(text, func(m string) string {
		if reFourDig.MatchString(m) {
			return "<cin>"
		}
		return m
	})
	text = reCurrency.ReplaceAllString(text, "<montant>")
	text = replaceUnlessAfter(reGrouped, text, "<montant>", false)
	text = replaceUnlessAfter(reDecimal, text, "<montant>", true)
	text = reLongNum.ReplaceAllString(text, "<num>")
	text = scrubWords(text)
	// SQLSTATE codes are error classes, not data: put them back.
	next := 0
	text = reSQLStateOut.ReplaceAllStringFunc(text, func(all string) string {
		if next >= len(codes) {
			return all
		}
		next++
		return "SQLSTATE " + codes[next-1][1]
	})
	text = strings.TrimSpace(reSpaces.ReplaceAllString(text, " "))
	if utf8.RuneCountInString(text) > max {
		text = string([]rune(text)[:max])
	}
	return text
}

// replacePaths rewrites Unix absolute paths not glued to a word, URL or ':'.
func replacePaths(text string) string {
	var b strings.Builder
	last := 0
	for _, m := range reUnixPath.FindAllStringIndex(text, -1) {
		if m[0] > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.:/", rune(text[m[0]-1])) {
			continue
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(RelativePath(text[m[0]:m[1]]))
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

var (
	reGoroutine = regexp.MustCompile(`^goroutine \d+ \[[\w ,.]+\]:$`)
	reGoFile    = regexp.MustCompile(`^\s+(.+?\.go):(\d+)(?:\s+\+0x[0-9a-f]+)?$`)
	reGoFunc    = regexp.MustCompile(`^([\w./*()\-\[\]]+)\((.*)\)$`)
	reJSAt      = regexp.MustCompile(`^\s*at\s+(?:(.+?)\s+\()?(.+?):(\d+):(\d+)\)?$`)
	reJSAtSign  = regexp.MustCompile(`^\s*([^@\s]*)@(.+?):(\d+):(\d+)$`)
	reSafeIdent = regexp.MustCompile(`^[\w$.<>*()/\[\]\- ]{0,200}$`)
	reCreatedBy = regexp.MustCompile(`^created by [\w./*()\-\[\]]+`)
)

func safeIdent(name string) string {
	if reSafeIdent.MatchString(name) {
		return name
	}
	return "<fn>"
}

func jsFile(url string) string {
	if at := strings.IndexAny(url, "?#"); at >= 0 {
		url = url[:at]
	}
	parts := strings.FieldsFunc(url, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return "<url>"
	}
	return parts[len(parts)-1]
}

// Stack keeps only recognised frame lines (Go and JavaScript), rewritten to
// function name + relative file:line. Panic values, arguments and any other
// line are dropped.
func Stack(input string, maxFrames int) string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
		if len(out) >= maxFrames*2 {
			break
		}
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)
		switch {
		case reGoroutine.MatchString(trimmed):
			out = append(out, trimmed)
		case reGoFile.MatchString(line):
			m := reGoFile.FindStringSubmatch(line)
			out = append(out, "\t"+RelativePath(m[1])+":"+m[2])
		case reJSAt.MatchString(line):
			m := reJSAt.FindStringSubmatch(line)
			location := jsFile(m[2]) + ":" + m[3] + ":" + m[4]
			if m[1] != "" {
				out = append(out, "    at "+safeIdent(m[1])+" ("+location+")")
			} else {
				out = append(out, "    at "+location) // anonymous: no parentheses, stays stable when re-read
			}
		case reJSAtSign.MatchString(line):
			m := reJSAtSign.FindStringSubmatch(line)
			out = append(out, safeIdent(m[1])+"@"+jsFile(m[2])+":"+m[3]+":"+m[4])
		case reGoFunc.MatchString(trimmed):
			m := reGoFunc.FindStringSubmatch(trimmed)
			out = append(out, safeIdent(m[1])+"(...)")
		case reCreatedBy.MatchString(trimmed):
			out = append(out, reCreatedBy.FindString(trimmed))
		}
	}
	return strings.Join(out, "\n")
}

// Frames extracts the function names of a scrubbed stack, top first; the
// Worker groups reports by them (no line numbers, no values).
func Frames(stack string, max int) []string {
	frames := []string{}
	for _, line := range strings.Split(stack, "\n") {
		if len(frames) >= max {
			break
		}
		line = strings.TrimSpace(line)
		switch {
		case strings.HasSuffix(line, "(...)"):
			name := strings.TrimSuffix(line, "(...)")
			if !strings.HasPrefix(name, "runtime.") && !strings.HasPrefix(name, "panic") && !strings.Contains(name, "telemetry.") {
				frames = append(frames, name)
			}
		case strings.HasPrefix(line, "at "):
			name := strings.TrimPrefix(line, "at ")
			if at := strings.Index(name, " ("); at > 0 {
				frames = append(frames, name[:at])
			} else if at := strings.LastIndex(name, ":"); at > 0 {
				frames = append(frames, strings.Trim(name, "()"))
			}
		case strings.Contains(line, "@"):
			name := line[:strings.Index(line, "@")]
			if name == "" {
				name = line[strings.Index(line, "@")+1:]
			}
			frames = append(frames, name)
		}
	}
	return frames
}
