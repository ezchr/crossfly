package player

import (
	"strings"
	"sync"
	"time"
)

// captures holds the text sent to players whose output is being captured, so that something running a command
// for a player (a bot acting on an admin's behalf) can read what the command answered. The player still sees it.
var captures sync.Map // *Player -> *capture

type capture struct {
	mu    sync.Mutex
	lines []string
	until time.Time
}

// CaptureOutput starts recording the messages and command output sent to p for the duration d (at most 10 s).
func (p *Player) CaptureOutput(d time.Duration) {
	captures.Store(p, &capture{until: time.Now().Add(min(d, 10*time.Second))})
}

// CapturedOutput stops recording for p and returns what was sent to it since CaptureOutput.
func (p *Player) CapturedOutput() []string {
	v, ok := captures.LoadAndDelete(p)
	if !ok {
		return nil
	}
	c := v.(*capture)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lines
}

func (p *Player) captured(text string) {
	v, ok := captures.Load(p)
	if !ok {
		return
	}
	c := v.(*capture)
	if time.Now().After(c.until) {
		captures.Delete(p)
		return
	}
	c.mu.Lock()
	if len(c.lines) < 50 {
		c.lines = append(c.lines, strings.TrimSpace(text))
	}
	c.mu.Unlock()
}
