package service

import (
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The log of a failed check goes to an agent, and so into its transcript.
// What looks like a secret goes out of it. The lines that tell of the
// failure must stay: a name of a file or a sentence with "token" in it is no
// secret. No list of forms is complete: docs/phone.md says so.

const removed = "[removed]"

const (
	// secretName is a name whose value is a secret. No dot follows it: that
	// is the name of a file.
	secretName = `(?:[\w.-]*(?i:token|secret|passw(?:or)?d|passphrase|api[_-]?key|credentials?|private[_-]?key|(?:access|account|encryption|signing|master|shared|session)[_-]?key)[\w-]*` +
		`|\b[A-Z0-9_]*(?:_KEY|_PASS|_PWD|_AUTH)|\b(?:PASS|PWD)|\b\w*[a-z]Pass|[\w.-]*[_-](?i:pass|pwd|auth)\b)`
	// logValue is one value: quoted, also inside a quoted text, or one word.
	logValue = `(?:\\+"(?:\\{3,}"|\\[^"\n]|[^\\\n])*|"(?:\\.|[^"\\\n])*"?|'(?:\\.|[^'\\\n])*'?|[^\s"'\\]\S*)`
)

// setValue is a logValue that starts with no "=": "a == b" compares.
const setValue = `(?:\\+"(?:\\{3,}"|\\[^"\n]|[^\\\n])*|"(?:\\.|[^"\\\n])*"?|'(?:\\.|[^'\\\n])*'?|[^=\s"'])\S*`

type logRule struct {
	is   *regexp.Regexp
	with string
}

func logRules(rules ...string) []logRule {
	var out []logRule
	for i := 0; i < len(rules); i += 2 {
		out = append(out, logRule{regexp.MustCompile(rules[i]), rules[i+1]})
	}
	return out
}

var (
	logTime = regexp.MustCompile(`(?m)^\d{4}-\d\d-\d\dT[\d:.]+Z ?`)
	// logTitle is a terminal's title with no end: it ends with its line.
	logTitle = regexp.MustCompile(`\x1b\][^\x07\x1b\n]*(?:\x07|\x1b\\)?`)

	// logForms are secrets that their own form tells, each with what to keep
	// of the match.
	logForms = logRules(
		`(?i)(authorization["'\\]*[ \t]*[:=][ \t]*)[^\n]+`, "${1}"+removed,
		`://[^/\s]+@`, "://"+removed+"@",
		`://[^/\s:@]*:[^\s]*[^/\s]@`, "://"+removed+"@", // a password with a slash in it
		`\b[\w.-]+:[^\s:@/]+@((?:tcp|unix)\(|[\w.-]+:\d)`, removed+"@${1}",
		`(/services/T\w+/B\w+/|/api/webhooks/\d+/)\S+`, "${1}"+removed,
		`([?&](?i:sig|signature|key|code|token|x-amz-signature)=)[^&\s"']+`, "${1}"+removed,
		`\bgh[a-z]_[\w.-]{10,}|\bgithub_pat_\w{10,}|\bglpat-[\w-]{10,}`, removed,
		`\b(?:AKIA|ASIA)[A-Z0-9]{12,}|\bAIza[\w-]{20,}|\bya29\.[\w.-]+`, removed,
		`\beyJ[\w-]{8,}\.[\w-]{8,}(?:\.[\w-]*)?`, removed,
		`\bxox[a-z]-[\w-]{10,}|\bxapp-[\w-]+|\bnpm_\w{20,}|\bpypi-[\w-]{16,}|\bsk-[\w-]{16,}`, removed,
		`\b[srp]k_(?:live|test)_\w+|\bwhsec_\w+|\bhf_\w{20,}|\bdop_v1_\w+|\bhvs\.[\w-]{16,}|\blin_api_\w+`, removed,
		`(?i)([\w.-]*(?:token|secret|passw(?:or)?d|passphrase|credential)[\w-]*\.[\w.-]*=|[\w.-]*[\w][_-]key=)`+setValue, "${1}"+removed, // NAME=value, whatever the name goes on with
		`(\bcurl\b[^\n]*?[ \t](?:-u|--user)[ \t=]?)`+logValue, "${1}"+removed,
		`(\bdocker[ \t]+login\b[^\n]*?[ \t]-p[ \t]?|\bsshpass[ \t]+-p[ \t]?|\bmysql\w*\b[^\n]*?[ \t]-p|\bredis-cli\b[^\n]*?[ \t]-a[ \t]+)`+logValue, "${1}"+removed,
		`([ \t]-(?:storepass|keypass|passin|passout)[ \t]+)`+logValue, "${1}"+removed,
		// a name in one field, its value in the next
		`((?i:name)["']?[ \t]*[:=][ \t]*["']?`+secretName+`["']?[ \t]*,?[ \t]*\n?[ \t]*["']?(?i:value)["']?[ \t]*[:=][ \t]*)`+logValue, "${1}"+removed,
		`("(?:pwd|pass|auth)\\?"[ \t]*:[ \t]*)`+logValue, "${1}"+removed,
		`((?i)passw(?:or)?d["']?[ \t]*:[ \t]*\n[ \t]*)("[^"\n]*"|'[^'\n]*')`, "${1}"+removed,
	)
	// The ones whose value can also be a sentence: see prose.
	logNamed  = regexp.MustCompile(`(` + secretName + `["'\\]*)([ \t]*(?:=>|:=|=|:)[ \t]*)(` + logValue + `)([ \t]*->[ \t]*` + logValue + `)?`)
	logFlag   = regexp.MustCompile(`(\B--?[\w-]*(?i:token|secret|passw(?:or)?d|passphrase|key|credential)[\w-]*[ \t]+)(` + logValue + `)`)
	logScheme = regexp.MustCompile(`(?i)(\b(?:bearer|basic)[ \t]+)([A-Za-z0-9+/_.=~-]{8,})`)
	logUser   = regexp.MustCompile(`([ \t](?:-u|--user)[ \t=]+)([^\s:]+:\S+)`)
	logUID    = regexp.MustCompile(`^(?:\d+:\d+|[\w./-]*/[\w-]+\.[a-z]+:\d{1,5})$`) // 1000:1000, or a line of a file
	logCookie = regexp.MustCompile(`(?i)(cookie["']?[ \t]*:[ \t]*)([^\n]+)`)
	logPhrase = regexp.MustCompile(`(?i)((?:passw(?:or)?d|passphrase): )([^\s"'\\][^\n]*)`) // it can have spaces
	logBlock  = regexp.MustCompile(`^([ \t]*).*` + secretName + `["']?[ \t]*[:=][ \t]*(?:[|>][+-]?|<<[-~]?["']?\w+["']?)[ \t]*$`)

	longRun = regexp.MustCompile(`(?:h1:)?[\w$+/-]{32,}`)
	setRun  = regexp.MustCompile(`=[\w+/-]{20,}`) // NAME=value: a shorter one is enough

	keyBegin = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	keyEnd   = regexp.MustCompile(`-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)
	keyRun   = regexp.MustCompile(`[A-Za-z0-9+/=]{16,}`)
	keyHead  = regexp.MustCompile(`^\W*(?:Proc-Type|DEK-Info|Version|Comment|Hash)?(?::.*)?$`)
	keyTail  = regexp.MustCompile(`^\W*[A-Za-z0-9+/]+={1,2}\W*$|^\W*=[A-Za-z0-9+/]{4}\W*$`)

	passName  = regexp.MustCompile(`(?i)passw(?:or)?d|passphrase|[_-](?:pass|pwd)\b|(?-i:[a-z]Pass|\bPWD)\b`)
	allDigits = regexp.MustCompile(`^\d+[,.;)\]}]*$`)

	// A value that starts so is a sentence about the name, not its value.
	proseWord = regexp.MustCompile(`^(?i:a|an|the|is|are|was|be|must|should|shall|can|cannot|can't|could|do|does|did|has|have|had|not|no|none|nil|null|undefined|true|false|empty|` +
		`expect|expected|expects|unexpected|got|want|wanted|need|needs|missing|invalid|incorrect|wrong|bad|unknown|required|expired|denied|failed|fail|error|too|at|in|of|for|from|to|` +
		`and|or|with|without|string|number|int|integer|bool|boolean|object|flag|option|argument|value|field|length|type|authentication|authorization)[,.;:)\]]*$`)
	proseCode = regexp.MustCompile(`^(?:\d{1,5}(?:[:,.;)]\d*)*[,.;:)]*|[A-Z]+(?:_[A-Z]+)+[,.;:)]*|["'][^\w"']{0,2}["'][,.;:)]*|[:=)\]}].*)$`)
)

// prose tells what follows name that says something about a secret and is
// none: a sentence, a small number or a line of a file, the name of a
// variable. A password can be a number.
func prose(name, value string) bool {
	if passName.MatchString(name) && allDigits.MatchString(value) {
		return false
	}
	word, _, _ := strings.Cut(value, " ")
	return proseWord.MatchString(word) || proseCode.MatchString(value)
}

// cleanLog is the end of a log that failed, safe to quote to an agent: plain
// lines, no value of a secret. The secrets go from all that was read before
// the end is cut out of it, so a key that starts above the cut is found.
func cleanLog(raw string) string {
	raw = lastPart(raw)
	text := ansi.Strip(logTitle.ReplaceAllString(strings.ToValidUTF8(raw, ""), ""))
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(text)
	text = plainText(text)
	text = logTime.ReplaceAllString(text, "")
	text = strings.Join(toError(noKeys(strings.Split(text, "\n"))), "\n")
	for _, r := range logForms {
		text = r.is.ReplaceAllString(text, r.with)
	}
	text = unlessProse(logPhrase, text)
	text = unlessProse(logCookie, text)
	text = noNamed(text)
	text = unlessProse(logFlag, text)
	text = logUser.ReplaceAllStringFunc(text, func(m string) string {
		p := logUser.FindStringSubmatch(m)
		if logUID.MatchString(p[2]) {
			return m
		}
		return p[1] + removed
	})
	text = logScheme.ReplaceAllStringFunc(text, func(m string) string {
		p := logScheme.FindStringSubmatch(m)
		if len(p[2]) < 20 && !strings.ContainsAny(p[2], "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ=+/") {
			return m // "basic structure"
		}
		return p[1] + removed
	})
	text = longRun.ReplaceAllStringFunc(text, unnamed)
	text = setRun.ReplaceAllStringFunc(text, func(m string) string { return "=" + unnamed(m[1:]) })
	return logEnd(strings.Split(text, "\n"))
}

// unlessProse takes the last group of re out of text, where it is no prose.
func unlessProse(re *regexp.Regexp, text string) string {
	return re.ReplaceAllStringFunc(text, func(m string) string {
		p := re.FindStringSubmatch(m)
		if prose(p[1], p[2]) {
			return m
		}
		return p[1] + removed
	})
}

// noNamed takes out the value that follows a secret's name, and the new one
// of a change ("old" -> "new").
func noNamed(text string) string {
	return logNamed.ReplaceAllStringFunc(text, func(m string) string {
		p := logNamed.FindStringSubmatch(m)
		name, sep, value := p[1], p[2], p[3]
		tight := sep == "=" && !strings.HasPrefix(value, "=") // NAME=value is an assignment, whatever the value
		if value != removed && (tight || !prose(name, value)) {
			value = removed
		}
		if p[4] != "" { // the new value is one, whatever the old one was
			return name + sep + value + " -> " + removed
		}
		return name + sep + value
	})
}

// noKeys takes the private keys out of lines: from a BEGIN to its END, or
// with one of them missing as far as the lines are a key's. It also takes
// the block of lines that belongs to a secret's name.
func noKeys(lines []string) []string {
	isKey := func(l string) bool { return keyRun.MatchString(l) || keyTail.MatchString(l) }
	var out []string
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		begin := keyBegin.FindStringIndex(l)
		if begin == nil {
			if end := keyEnd.FindStringIndex(l); end != nil { // its start is not here
				for len(out) > 0 && isKey(out[len(out)-1]) {
					out = out[:len(out)-1]
				}
				before := l[:end[0]]
				if isKey(before) {
					before = ""
				}
				l = before + removed + l[end[1]:]
			}
			out = append(out, l)
			if b := logBlock.FindStringSubmatch(l); b != nil {
				for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || len(lines[i+1])-len(strings.TrimLeft(lines[i+1], " ")) > len(b[1])) {
					i++
				}
				out = append(out, b[1]+"  "+removed)
			}
			continue
		}
		rest := l[begin[1]:]
		if end := keyEnd.FindStringIndex(rest); end != nil {
			lines[i] = l[:begin[0]] + removed + rest[end[1]:]
			i-- // the line can hold another one
			continue
		}
		if keyRun.MatchString(rest) || strings.TrimSpace(rest) == "" {
			rest = ""
		}
		out = append(out, l[:begin[0]]+removed+rest)
		for i+1 < len(lines) && !keyBegin.MatchString(lines[i+1]) {
			next := lines[i+1]
			if end := keyEnd.FindStringIndex(next); end != nil {
				lines[i+1] = next[end[1]:]
				break
			}
			if !isKey(next) && !keyHead.MatchString(next) {
				break
			}
			i++
		}
	}
	return out
}

// unnamed takes out a long run that looks random, for the values that no
// name tells: small and large letters and many digits. A commit has no large
// letter, a digest says its kind, the name of a test starts so, and a path
// has a word between two slashes.
func unnamed(run string) string {
	for _, known := range []string{"h1:", "sha1-", "sha256-", "sha384-", "sha512-", "$s", "_$s", "Test", "test"} {
		if strings.HasPrefix(run, known) {
			return run
		}
	}
	small, large, digits := 0, 0, 0
	for _, r := range run {
		switch {
		case r >= 'a' && r <= 'z':
			small++
		case r >= 'A' && r <= 'Z':
			large++
		case r >= '0' && r <= '9':
			digits++
		}
	}
	if small < 5 || large < 5 || digits < 4 {
		return run
	}
	if parts := strings.Split(run, "/"); len(parts) > 1 && slices.ContainsFunc(parts, isWord) {
		return run
	}
	return removed
}

// isWord: s is four small letters or more, and nothing else.
func isWord(s string) bool {
	return len(s) >= 4 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz-_") == ""
}

// cleanMost is how much of a log is cleaned: far more than goes, and more
// than a private key is long.
const cleanMost = 8 * failLogBytes

// lastPart is the cleanMost bytes up to the runner's last error. What the
// cut leaves of a line goes too: it can be the end of a secret.
func lastPart(raw string) string {
	for end := len(raw); end > 0; {
		i := strings.LastIndex(raw[:end], runnerError)
		if i < 0 {
			break
		}
		if i == 0 || raw[i-1] == '\n' || strings.HasSuffix(raw[:i], "Z ") { // it starts the line, or its time does
			if n := strings.IndexByte(raw[i:], '\n'); n >= 0 {
				raw = raw[:i+n]
			}
			break
		}
		end = i
	}
	if n := len(raw) - cleanMost; n > 0 {
		raw = raw[n:]
		for _, end := range []string{"\n\r", " "} { // one endless line has only words
			if i := strings.IndexAny(raw, end); i >= 0 {
				raw = raw[i:]
				break
			}
		}
	}
	return raw
}

// runnerError starts a line of GitHub's runner that says what failed.
const runnerError = "##[error]"

// toError is lines up to the runner's last error: what it says after that is
// only its cleanup.
func toError(lines []string) []string {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], runnerError) {
			return lines[:i+1]
		}
	}
	return lines
}

// logEnd is the last lines that go to the agent.
func logEnd(lines []string) string {
	lines = slices.DeleteFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "" })
	size, from := 0, len(lines)
	for from > 0 && len(lines)-from < failLogLines && size+len(lines[from-1])+1 <= failLogBytes {
		from--
		size += len(lines[from]) + 1
	}
	if from == len(lines) && from > 0 { // one line is longer than all that goes
		last := lines[from-1]
		return strings.ToValidUTF8(last[len(last)-failLogBytes+1:], "")
	}
	return strings.Join(lines[from:], "\n")
}
