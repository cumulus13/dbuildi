// dbuildi — a docker build / buildx log parser with a progress bar, per-severity
// colors, Growl (GNTP) notifications and a non-zero exit code when the build fails.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "dev" // set at build time: -ldflags "-X main.version=..."
const appName = "Docker STDIN"

var growlEvents = []string{"error", "failed", "warning", "warn", "debug", "success", "cached", "step", "progress", "info"}

func main() { os.Exit(run()) }

func findIcon(explicit string) string {
	if explicit != "" {
		return explicit
	}
	var cands []string
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "dbuildi.png"))
	}
	cands = append(cands, "dbuildi.png")
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func run() int {
	var (
		sticky, noGrowl, debug, strict, noColor, noProgress, showVer bool
		logFile, gHost, iconPath, notify                             string
		gPort                                                        int
	)
	fs := flag.NewFlagSet("dbuildi", flag.ExitOnError)
	fs.BoolVar(&sticky, "s", false, "make notifications sticky")
	fs.BoolVar(&sticky, "sticky", false, "make notifications sticky")
	fs.BoolVar(&noGrowl, "no-growl", false, "disable Growl/GNTP notifications")
	fs.StringVar(&logFile, "log", "", "also append raw log lines to FILE")
	fs.BoolVar(&debug, "debug", false, "verbose per-line debug output")
	fs.BoolVar(&strict, "strict", false, "treat ANY error-level line as a failed build")
	fs.BoolVar(&noColor, "no-color", false, "disable colors")
	fs.BoolVar(&noProgress, "no-progress", false, "disable the progress bar")
	fs.StringVar(&gHost, "growl-host", "127.0.0.1", "Growl host")
	fs.IntVar(&gPort, "growl-port", 23053, "GNTP port")
	fs.StringVar(&iconPath, "icon", "", "path to a PNG icon (default: dbuildi.png next to the binary)")
	fs.StringVar(&notify, "notify", "warning,error,failed,debug,success,progress", "levels sent to Growl (comma-separated)")
	fs.BoolVar(&showVer, "version", false, "print version and exit")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "dbuildi %s — docker build log parser\n\nUsage:\n  docker build . 2>&1 | dbuildi [options]\n\nOptions:\n", version)
		fs.PrintDefaults()
	}
	_ = fs.Parse(os.Args[1:])
	if showVer {
		fmt.Println("dbuildi", version)
		return 0
	}
	if isTTY(os.Stdin) {
		fs.Usage()
		fmt.Fprintln(os.Stderr, "\nstdin is a terminal; pipe docker output into dbuildi (don't forget 2>&1).")
		return 2
	}

	ui := NewUI(!noColor, !noProgress)
	notifySet := map[string]bool{}
	for _, l := range strings.Split(notify, ",") {
		if l = strings.TrimSpace(l); l != "" {
			notifySet[l] = true
		}
	}
	if notifySet["warning"] {
		notifySet["warn"] = true
	}

	// --- Growl ---
	var growl *Growl
	if !noGrowl {
		icon := findIcon(iconPath)
		if icon == "" && debug {
			ui.Log("2", "icon not found (dbuildi.png)")
		}
		g, err := NewGrowl(gHost, gPort, appName, growlEvents, icon, func(e error) {
			ui.Log(sgrRed, "Growl publish failed: "+e.Error())
		})
		if err != nil {
			ui.Log(sgrRed, "Growl registration failed: "+err.Error())
		} else {
			growl = g
			ui.Log(sgrWarnY, "Growl registered")
		}
	}
	publish := func(level, msg string) {
		if growl != nil && notifySet[level] {
			growl.Publish(level, msg, sticky)
		}
	}

	var logFH *os.File
	if logFile != "" {
		f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			ui.Log(sgrRed, "cannot open log file: "+err.Error())
		} else {
			logFH = f
			defer f.Close()
		}
	}

	// --- Ctrl+C ---
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		ui.Finish()
		ui.Log(sgrRed, "Interrupted by user")
		os.Exit(130)
	}()

	tr := NewTracker()
	var (
		taskStarted bool
		fatal       bool
		errCount    int
		warnCount   int
		errorIDs    = map[string]bool{}
		errBlock    bool
	)

	handle := func(line string) {
		if strings.TrimSpace(line) == "" {
			return
		}
		if debug {
			ui.Log("2", fmt.Sprintf("%q", line))
		}
		if logFH != nil {
			fmt.Fprintln(logFH, line)
		}
		p := ParseLine(line)

		// ---- Step ----
		if st := MatchStep(line); st != nil {
			done, total, first := tr.Update(st)
			ui.SetTask(st.Desc, done, total)
			taskStarted = true
			level := "progress"
			style := "step"
			switch st.Hint {
			case "error":
				level, style = "error", "error"
				errCount++
				fatal = true
				if st.ID != "" {
					errorIDs[st.ID] = true
				}
				errBlock = true
			case "cached":
				style = "cached"
			}
			if st.Hint == "error" || first {
				ts := ui.Paint(sgrDate, "["+now()+"] ")
				lbl := ui.Paint(sgrStep, tr.Label(st.ID)+" ")
				ui.Println(ts + lbl + ui.Paint(levelSGR[style], line))
			}
			publish(level, fmt.Sprintf("%d/%d: %s", st.Cur, st.Total, st.Desc))
			return
		}

		// ---- Regular line ----
		if reErrHeader.MatchString(line) {
			errBlock = true
		}
		res := Classify(line)
		level := res.Level
		if level == "info" && (errBlock || (p.ID != "" && errorIDs[p.ID])) {
			level = "errctx"
		}
		switch level {
		case "error", "failed":
			errCount++
			if res.Fatal {
				fatal = true
			}
		case "warning":
			warnCount++
		}
		if res.Fatal {
			errBlock = false // "failed to solve" closes the context block
		}
		ts := ui.Paint(sgrDate, "["+now()+"] ")
		lbl := ui.Paint(sgrStep, tr.Label(p.ID)+" ")
		ui.Println(ts + lbl + ui.Paint(levelSGR[level], line))
		publish(level, line)
	}

	rd := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		raw, err := rd.ReadString('\n')
		if raw != "" {
			raw = strings.TrimRight(raw, "\n")
			// Docker TTY progress uses \r — process each segment separately
			for _, seg := range strings.Split(raw, "\r") {
				handle(strip(seg))
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				ui.Log(sgrRed, "read error: "+err.Error())
			}
			break
		}
	}

	if taskStarted && !fatal {
		ui.SetTask("done", tr.Total(), tr.Total())
	}
	ui.Finish()

	failed := fatal || (strict && errCount > 0)
	code := 0
	if failed {
		msg := fmt.Sprintf("Build failed — %d error(s), %d warning(s)", errCount, warnCount)
		ui.Log(sgrRed, msg)
		if growl != nil && notifySet["error"] {
			growl.Publish("error", fmt.Sprintf("Build failed: %d error(s)", errCount), true)
		}
		code = 1
	} else {
		msg := fmt.Sprintf("Build process finished — %d warning(s)", warnCount)
		if errCount > 0 {
			msg += fmt.Sprintf(", %d error-level line(s) (not fatal; use --strict to fail on them)", errCount)
		}
		ui.Log(sgrGreen, msg)
		if growl != nil {
			growl.Publish("success", "Build process finished", true)
		}
	}
	if growl != nil {
		growl.Close()
	}
	return code
}

func now() string { return time.Now().Format("2006/01/02 15:04:05.000") }

func strip(s string) string { return reAnsi.ReplaceAllString(s, "") }
