package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Result is the classification of a single log line.
type Result struct {
	Level string // error, failed, warning, debug, success, cached, info
	Fatal bool   // true when the line is a build-failure message emitted by Docker itself
}

// Parsed is a line split according to the BuildKit plain-progress format.
//
//	#5 0.345 Collecting x   -> ID=5 Payload="Collecting x" Output=true  (RUN output)
//	#5 ERROR: process ...   -> ID=5 Payload="ERROR: process ..." Output=false (Docker message)
type Parsed struct {
	ID      string
	Payload string
	Output  bool
}

var (
	reBK     = regexp.MustCompile(`^#(\d+)\s+(.*)$`)
	reBKTime = regexp.MustCompile(`^\d+\.\d+(?:\s(.*))?$`)
)

func ParseLine(line string) Parsed {
	m := reBK.FindStringSubmatch(line)
	if m == nil {
		return Parsed{Payload: line}
	}
	p := Parsed{ID: m[1], Payload: m[2]}
	if t := reBKTime.FindStringSubmatch(m[2]); t != nil {
		p.Payload = t[1]
		p.Output = true
	}
	return p
}

// Word boundary: a keyword only counts as a level when it is NOT glued to
// identifier characters (letters, digits, _ - . / \). This is what separates
// "ERROR:" from "liberror-perl", "python3-debug", "error_handler", etc.
const (
	bPre = `(?:^|[^A-Za-z0-9_\-./\\])`
)

const (
	kwError = `ERROR|ERR|FATAL|CRITICAL|CRIT|PANIC|SEVERE|EMERG|ALERT`
	kwWarn  = `WARNING|WARN`
	kwDebug = `DEBUG|TRACE|VERBOSE`
	kwInfo  = `INFO|NOTICE`
	kwAll   = kwError + `|` + kwWarn + `|` + kwDebug + `|` + kwInfo
)

func kwLevel(kw string) string {
	switch strings.ToUpper(kw) {
	case "ERROR", "ERR", "FATAL", "CRITICAL", "CRIT", "PANIC", "SEVERE", "EMERG", "ALERT":
		return "error"
	case "WARNING", "WARN":
		return "warning"
	case "DEBUG", "TRACE", "VERBOSE":
		return "debug"
	}
	return "info"
}

type rule struct {
	re    *regexp.Regexp
	level string
}

func rules(level string, pats ...string) []rule {
	out := make([]rule, 0, len(pats))
	for _, p := range pats {
		out = append(out, rule{regexp.MustCompile(p), level})
	}
	return out
}

func anyMatch(res []*regexp.Regexp, s string) bool {
	for _, r := range res {
		if r.MatchString(s) {
			return true
		}
	}
	return false
}

func compileAll(pats ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(pats))
	for i, p := range pats {
		out[i] = regexp.MustCompile(p)
	}
	return out
}

var (
	// Failure messages owned by Docker itself (not RUN output).
	reFatal = compileAll(
		`(?i)failed to solve`,
		`(?i)did not complete successfully`,
		`(?i)returned a non-zero code:?\s*[1-9]`,
		`(?i)executor failed running`,
		`(?i)^\s*error response from daemon`,
		`(?i)^docker: (?:error|invalid)`,
		`(?i)\bfailed to (?:compute cache key|read dockerfile|resolve source metadata|build)\b`,
	)

	reZeroCount = regexp.MustCompile(`(?i)\b(?:0|no|zero) (?:errors?|warnings?|failures?)\b|\b(?:errors?|warnings?|failures?)\s*[:=]\s*0\b|\b0 failed\b`)

	reSuccess = compileAll(
		`^\s*Successfully (?:built|tagged|installed|pushed)\b`,
		`^\s*writing image sha256:`,
		`^\s*naming to\b`,
		`(?:^|[\s\[(])SUCCESS(?:FUL)?(?:$|[\s,;)\]:!])`,
	)

	reCached = compileAll(
		`(?i)^\s*(?:=>\s+)?cached\b`,
		`(?i)using cache\b`,
	)

	// Package-manager "noise" lines: package/module names may contain level words.
	reNoise = regexp.MustCompile(`^\s*(?:(?:Get|Hit|Ign):\d+\s|(?:Unpacking|Setting up|Selecting|Preparing to unpack|Collecting|Downloading|Using cached|Requirement already satisfied|Installing collected packages|Processing triggers|Reading package lists|Building dependency tree|Fetched|Obtaining|Building wheel|Created wheel|Stored in directory)\b)`)

	toolRules = concat(
		rules("error",
			`^\s*npm (?:ERR!|error)\b`,
			`^\s*E: `,
			`^\s*Err:\d+`,
			`^\s*(?:fatal|panic):\s`,
			`^\s*Traceback \(most recent call last\)`,
			`^\s*error\[E\d+\]`,
			`^[^\s:]+:\d+(?::\d+)?:\s*(?:fatal )?error\b`,
			`^\.?/?[\w./-]+\.go:\d+:\d+:\s`,
			`^\s*curl: \(\d+\)`,
			`(?i):\s*command not found\s*$`,
			`(?i)\bno such file or directory\b`,
			`(?i)\bpermission denied\b`,
			`(?i)\bunable to locate package\b`,
			`(?i)\bcannot find module\b`,
			`(?i)\bcould not resolve host\b`,
			`(?i)\bconnection refused\b`,
			// Named exceptions: ModuleNotFoundError: ..., java.lang.RuntimeException: ...
			`(?:^|\s)[A-Za-z_][\w.]*(?:Error|Exception):\s`,
		),
		rules("warning",
			`^\s*npm (?:WARN|warn)\b`,
			`^\s*W: `,
			`^[^\s:]+:\d+(?::\d+)?:\s*warning\b`,
			`(?:^|\s)\w*Warning:\s`,
			`(?i)^\s*deprecat(?:ed|ion)\b`,
			`(?i)\btemporary failure\b`,
			`^\s*Retrying\b`,
			`(?i)\btimed out\b`,
		),
		rules("failed",
			`(?i)^\s*failed (?:to|with)\b`,
			`(?i)\b(?:command|build|step|test|download|install|pull)s? failed\b`,
		),
	)

	// level=debug  /  "level":"warn"  /  severity=error
	reStructured = regexp.MustCompile(`(?i)` + bPre + `(?:level|lvl|severity|"level"|"severity")["']?\s*[=:]\s*["']?(` + kwAll + `)\b`)

	// [ERROR]  (WARN)  ERROR:  warning!   — near the start of the line only (<= 48 chars)
	reDelimited = regexp.MustCompile(`(?i)` + bPre + `(?:\[(` + kwAll + `)\]|\((` + kwAll + `)\)|(` + kwAll + `)[:!])`)

	// Standalone UPPERCASE ERROR / WARN / DEBUG (not DEBUG=1, not a package name)
	reBare = regexp.MustCompile(`(?:^|[\s\[(])(ERROR|FATAL|CRITICAL|PANIC|WARN|WARNING|DEBUG|FAILED)(?:$|[\s,;)\]])`)
)

func concat(a ...[]rule) []rule {
	var out []rule
	for _, x := range a {
		out = append(out, x...)
	}
	return out
}

const maxLevelPos = 48

// Classify assigns a level to one ANSI-free line.
func Classify(line string) Result {
	p := ParseLine(line)
	return classifyPayload(p.Payload, p.Output)
}

func classifyPayload(s string, isOutput bool) Result {
	// 1. Docker's own failures (not program output that happens to contain those words).
	if !isOutput && anyMatch(reFatal, s) {
		return Result{"error", true}
	}
	// 2. Summaries such as "0 errors", "no warnings" ...
	if reZeroCount.MatchString(s) {
		return Result{Level: "info"}
	}
	if anyMatch(reSuccess, s) {
		return Result{Level: "success"}
	}
	if anyMatch(reCached, s) {
		return Result{Level: "cached"}
	}
	if reNoise.MatchString(s) {
		return Result{Level: "info"}
	}
	// 3. Tool-specific patterns (npm, apt, gcc, python, rust, go ...)
	for _, r := range toolRules {
		if r.re.MatchString(s) {
			return Result{Level: r.level}
		}
	}
	// 4. Structured logs
	if m := reStructured.FindStringSubmatch(s); m != nil {
		return Result{Level: kwLevel(m[1])}
	}
	// 5. Delimited keyword near the start of the line
	if loc := reDelimited.FindStringSubmatchIndex(s); loc != nil && loc[0] <= maxLevelPos {
		for g := 1; g <= 3; g++ {
			if loc[2*g] >= 0 {
				return Result{Level: kwLevel(s[loc[2*g]:loc[2*g+1]])}
			}
		}
	}
	// 6. Standalone uppercase word
	if m := reBare.FindStringSubmatch(s); m != nil {
		switch m[1] {
		case "FAILED":
			return Result{Level: "failed"}
		case "WARN", "WARNING":
			return Result{Level: "warning"}
		case "DEBUG":
			return Result{Level: "debug"}
		default:
			return Result{Level: "error"}
		}
	}
	return Result{Level: "info"}
}

// Used for debugging and tests.
func (r Result) String() string { return fmt.Sprintf("%s(fatal=%v)", r.Level, r.Fatal) }
