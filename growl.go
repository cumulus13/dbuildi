package main

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// Growl is a minimal GNTP/1.0 client (no dependencies, no encryption/password).
type Growl struct {
	addr   string
	app    string
	events []string
	icon   []byte
	iconID string
	ch     chan notif
	wg     sync.WaitGroup
	mu     sync.Mutex
	recent map[string]time.Time
	onErr  func(error)
}

type notif struct {
	level, title, text string
	sticky             bool
}

func NewGrowl(host string, port int, app string, events []string, iconPath string, onErr func(error)) (*Growl, error) {
	g := &Growl{
		addr: fmt.Sprintf("%s:%d", host, port), app: app, events: events,
		ch: make(chan notif, 64), recent: map[string]time.Time{}, onErr: onErr,
	}
	if iconPath != "" {
		if b, err := os.ReadFile(iconPath); err == nil {
			g.icon = b
			sum := md5.Sum(b)
			g.iconID = hex.EncodeToString(sum[:])
		}
	}
	if err := g.register(); err != nil {
		return nil, err
	}
	g.wg.Add(1)
	go g.worker()
	return g, nil
}

func clean(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	return s
}

func (g *Growl) resource(sb *strings.Builder) {
	if g.icon == nil {
		return
	}
	fmt.Fprintf(sb, "Identifier: %s\r\nLength: %d\r\n\r\n", g.iconID, len(g.icon))
	sb.Write(g.icon)
	sb.WriteString("\r\n\r\n")
}

func (g *Growl) register() error {
	var sb strings.Builder
	sb.WriteString("GNTP/1.0 REGISTER NONE\r\n")
	fmt.Fprintf(&sb, "Application-Name: %s\r\n", g.app)
	if g.icon != nil {
		fmt.Fprintf(&sb, "Application-Icon: x-growl-resource://%s\r\n", g.iconID)
	}
	fmt.Fprintf(&sb, "Notifications-Count: %d\r\n\r\n", len(g.events))
	for _, e := range g.events {
		fmt.Fprintf(&sb, "Notification-Name: %s\r\nNotification-Display-Name: %s\r\nNotification-Enabled: True\r\n", e, e)
		if g.icon != nil {
			fmt.Fprintf(&sb, "Notification-Icon: x-growl-resource://%s\r\n", g.iconID)
		}
		sb.WriteString("\r\n")
	}
	g.resource(&sb)
	return g.send(sb.String())
}

func (g *Growl) send(payload string) error {
	c, err := net.DialTimeout("tcp", g.addr, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := c.Write([]byte(payload)); err != nil {
		return err
	}
	r := bufio.NewReader(c)
	first, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.Contains(first, "-OK") {
		// read the remaining headers for the error message
		var msg []string
		for {
			l, err := r.ReadString('\n')
			l = strings.TrimSpace(l)
			if err != nil || l == "" {
				break
			}
			msg = append(msg, l)
		}
		return fmt.Errorf("GNTP: %s %s", strings.TrimSpace(first), strings.Join(msg, "; "))
	}
	return nil
}

func (g *Growl) worker() {
	defer g.wg.Done()
	for n := range g.ch {
		var sb strings.Builder
		sb.WriteString("GNTP/1.0 NOTIFY NONE\r\n")
		fmt.Fprintf(&sb, "Application-Name: %s\r\nNotification-Name: %s\r\n", g.app, n.level)
		fmt.Fprintf(&sb, "Notification-Title: %s\r\nNotification-Text: %s\r\n", clean(n.title), clean(n.text))
		fmt.Fprintf(&sb, "Notification-Sticky: %s\r\n", map[bool]string{true: "True", false: "False"}[n.sticky])
		if g.icon != nil {
			fmt.Fprintf(&sb, "Notification-Icon: x-growl-resource://%s\r\n", g.iconID)
		}
		sb.WriteString("\r\n")
		g.resource(&sb)
		if err := g.send(sb.String()); err != nil && g.onErr != nil {
			g.onErr(err)
		}
	}
}

// Publish is non-blocking; identical messages within 2 seconds are dropped to avoid flooding.
func (g *Growl) Publish(level, text string, sticky bool) {
	key := level + "\x00" + text
	g.mu.Lock()
	if t, ok := g.recent[key]; ok && time.Since(t) < 2*time.Second {
		g.mu.Unlock()
		return
	}
	g.recent[key] = time.Now()
	if len(g.recent) > 512 {
		g.recent = map[string]time.Time{key: time.Now()}
	}
	g.mu.Unlock()
	n := notif{level: level, title: fmt.Sprintf("[%s] %s", strings.ToUpper(level), g.app), text: text, sticky: sticky}
	select {
	case g.ch <- n:
	default: // queue full -> drop
	}
}

// Close waits for the queue to flush (3 seconds max).
func (g *Growl) Close() {
	close(g.ch)
	done := make(chan struct{})
	go func() { g.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
