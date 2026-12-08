package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Colors identical to the Python (rich) version, expressed as SGR codes.
var levelSGR = map[string]string{
	"error":    "5;37;41",           // white on red blink
	"failed":   "31;43",             // red on yellow
	"warning":  "30;48;2;255;255;0", // black on #FFFF00
	"warn":     "30;48;2;255;255;0",
	"debug":    "30;48;2;255;170;0", // black on #FFAA00
	"success":  "30;48;2;170;255;0", // black on #AAFF00
	"cached":   "30;48;2;85;170;0",  // black on #55AA00
	"step":     "37;44",             // white on blue
	"progress": "1;34",              // bold blue
	"info":     "38;2;0;255;255",    // #00FFFF
	"errctx":   "38;2;255;85;85",    // error context block (new)
}

const (
	sgrDate  = "1;38;2;255;85;255" // bold #FF55FF
	sgrStep  = "1;36"              // bold cyan
	sgrWarnY = "38;2;255;255;0"    // #FFFF00
	sgrRed   = "31"
	sgrGreen = "32"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type UI struct {
	mu      sync.Mutex
	out     *os.File
	color   bool
	live    bool
	width   int
	active  bool
	desc    string
	done    int
	total   int
	frame   int
	start   time.Time
	drawn   bool
	stop    chan struct{}
	stopped bool
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func termWidth() int {
	if c, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && c > 20 {
		return c
	}
	cmd := exec.Command("stty", "size")
	if tty, err := os.Open("/dev/tty"); err == nil {
		defer tty.Close()
		cmd.Stdin = tty
		if b, err := cmd.Output(); err == nil {
			f := strings.Fields(string(b))
			if len(f) == 2 {
				if w, err := strconv.Atoi(f[1]); err == nil && w > 20 {
					return w
				}
			}
		}
	}
	return 80
}

func NewUI(color, progress bool) *UI {
	tty := isTTY(os.Stdout)
	u := &UI{out: os.Stdout, start: time.Now(), stop: make(chan struct{})}
	u.color = color && tty && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	u.live = progress && tty
	if u.live {
		u.width = termWidth()
		go u.ticker()
	}
	return u
}

// Paint wraps text in SGR codes when colors are enabled.
func (u *UI) Paint(sgr, s string) string {
	if !u.color || sgr == "" {
		return s
	}
	return "\x1b[" + sgr + "m" + s + "\x1b[0m"
}

func (u *UI) clearLine() {
	if u.drawn {
		fmt.Fprint(u.out, "\r\x1b[2K")
		u.drawn = false
	}
}

// Println prints one log line above the progress bar.
func (u *UI) Println(s string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearLine()
	fmt.Fprintln(u.out, s)
	u.draw()
}

// Log is the equivalent of rich's console.log (with a clock timestamp).
func (u *UI) Log(sgr, msg string) {
	u.Println(u.Paint("2", time.Now().Format("[15:04:05]")) + " " + u.Paint(sgr, msg))
}

func (u *UI) SetTask(desc string, done, total int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.active {
		u.start = time.Now()
	}
	u.active = true
	u.desc, u.done, u.total = desc, done, total
}

func (u *UI) Finish() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stopped {
		return
	}
	u.stopped = true
	if u.live {
		close(u.stop)
	}
	u.active = false
	u.clearLine() // transient: the bar is removed when finished
}

func (u *UI) ticker() {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-u.stop:
			return
		case <-t.C:
			u.mu.Lock()
			if !u.stopped {
				u.frame++
				u.clearLine()
				u.draw()
			}
			u.mu.Unlock()
		}
	}
}

// draw must be called with mu held.
func (u *UI) draw() {
	if !u.live || !u.active || u.stopped {
		return
	}
	el := time.Since(u.start)
	elapsed := fmt.Sprintf("%d:%02d:%02d", int(el.Hours()), int(el.Minutes())%60, int(el.Seconds())%60)
	const barW = 24
	filled := 0
	if u.total > 0 {
		filled = barW * u.done / u.total
		if filled > barW {
			filled = barW
		}
	}
	bar := u.Paint("38;2;249;38;114", strings.Repeat("━", filled)) +
		u.Paint("38;2;58;58;58", strings.Repeat("━", barW-filled))
	descW := u.width - barW - len(elapsed) - 6
	if descW < 10 {
		descW = 10
	}
	d := u.desc
	if utf8.RuneCountInString(d) > descW {
		r := []rune(d)
		d = string(r[:descW-1]) + "…"
	}
	line := u.Paint(sgrGreen, spinnerFrames[u.frame%len(spinnerFrames)]) + " " +
		u.Paint("1;34", d) + " " + bar + " " + u.Paint("33", elapsed)
	fmt.Fprint(u.out, line)
	u.drawn = true
}
