//go:build crossfly_full

package commands

import (
	"bufio"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/df-mc/dragonfly/server"
	"github.com/df-mc/dragonfly/server/cmd"
	"github.com/df-mc/dragonfly/server/player"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// srvs and ops are set by Register and RegisterMissing.
var (
	srvMu sync.Mutex
	srvs  []*server.Server // the servers commands were registered for, in order
	ops   *Operators
)

// addServer adds s to the servers commands were registered for.
func addServer(s *server.Server) {
	srvMu.Lock()
	defer srvMu.Unlock()
	if !slices.Contains(srvs, s) {
		srvs = append(srvs, s)
	}
}

// serverOf returns the server a command runs on: with several servers in one process, the one whose
// Overworld, Nether or End tx is in, else the one src is a player of, else the first one registered.
func serverOf(src cmd.Source, tx *world.Tx) *server.Server {
	srvMu.Lock()
	all := slices.Clone(srvs)
	srvMu.Unlock()
	switch len(all) {
	case 0:
		return nil
	case 1:
		return all[0]
	}
	if tx != nil {
		w := tx.World()
		for _, s := range all {
			if w == s.World() || w == s.Nether() || w == s.End() {
				return s
			}
		}
	}
	if p, ok := src.(*player.Player); ok {
		for _, s := range all {
			if _, ok := s.Player(p.UUID()); ok {
				return s
			}
		}
	}
	return all[0]
}

// OperatorFunc, when set, decides who may run operator commands in place of the Operators list: for a server
// with admins of its own (RegisterMissing).
var OperatorFunc func(p *player.Player) bool

// RegisterMissing registers the vanilla commands (the basic ones and Crossfly Full's /setblock, /fill and
// /summon) that no command registered before already uses the name or an alias of, so a server keeps its
// own versions of some and still gets the rest. Set OperatorFunc first for who may run them.
//
// The commands go to the server's own command registry (server.Config.Commands, by default that of the cmd
// package), and run on the server they were run from when several servers share one process.
func RegisterMissing(s *server.Server) {
	addServer(s)
	reg := s.Commands()
	all := append(coreCommands(), extraCommands()...)
	for _, c := range all {
		taken := false
		for _, name := range append([]string{c.Name()}, c.Aliases()...) {
			if _, ok := reg.ByAlias(name); ok {
				taken = true
				break
			}
		}
		if !taken {
			reg.Register(c)
		}
	}
}

// Register registers the basic vanilla commands for srv, with ops as the operators.
func Register(s *server.Server, o *Operators) {
	addServer(s)
	ops = o
	for _, c := range coreCommands() {
		s.Commands().Register(c)
	}
}

// RunConsole runs the commands typed on r (the server's standard input) as the console, until r ends. A line may
// start with a slash or not.
func RunConsole(r io.Reader, log *slog.Logger) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "/")
		name, args, _ := strings.Cut(line, " ")
		s := serverOf(nil, nil)
		c, ok := s.Commands().ByAlias(name)
		if !ok {
			log.Info("Unknown command: " + name + ". Commands: " + commandNames(s.Commands()))
			continue
		}
		src := Console{log: log}
		<-s.World().Do(func(tx *world.Tx) { c.Execute(args, src, tx) }).Done()
	}
}

// commandNames lists the registered commands.
func commandNames(reg *cmd.Registry) string {
	var names []string
	for alias, c := range reg.Commands() {
		if alias == c.Name() {
			names = append(names, alias)
		}
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// Console is the command source of the server console. It runs every command.
type Console struct {
	log *slog.Logger
}

// Name ...
func (Console) Name() string { return "Server" }

// Position is the world spawn.
func (Console) Position() mgl64.Vec3 { return serverOf(nil, nil).World().Spawn().Vec3Centre() }

// SendCommandOutput logs the output of a command.
func (c Console) SendCommandOutput(o *cmd.Output) {
	for _, m := range o.Messages() {
		c.log.Info(m.String())
	}
	for _, e := range o.Errors() {
		c.log.Error(e.Error())
	}
}

// op is embedded in commands only operators (and the console) may run.
type op struct{}

// Allow ...
func (op) Allow(src cmd.Source) bool { return isOp(src) }

// isOp reports whether src may run operator commands.
func isOp(src cmd.Source) bool {
	switch s := src.(type) {
	case Console:
		return true
	case *player.Player:
		if OperatorFunc != nil {
			return OperatorFunc(s)
		}
		return ops != nil && ops.Is(s)
	}
	return false
}

// playersOf returns the players among targets.
func playersOf(targets []cmd.Target) []*player.Player {
	var out []*player.Player
	for _, t := range targets {
		if p, ok := t.(*player.Player); ok {
			out = append(out, p)
		}
	}
	return out
}

// targetsOrSelf returns the players among t, or the source if t is not set and it is a player.
func targetsOrSelf(src cmd.Source, t cmd.Optional[[]cmd.Target], o *cmd.Output) ([]*player.Player, bool) {
	if targets, ok := t.Load(); ok {
		players := playersOf(targets)
		if len(players) == 0 {
			o.Error("No player was found")
			return nil, false
		}
		return players, true
	}
	p, ok := src.(*player.Player)
	if !ok {
		o.Error("A player target is needed when run from the console")
		return nil, false
	}
	return []*player.Player{p}, true
}

// names joins the names of players.
func names(players []*player.Player) string {
	n := make([]string, len(players))
	for i, p := range players {
		n[i] = p.Name()
	}
	return strings.Join(n, ", ")
}
