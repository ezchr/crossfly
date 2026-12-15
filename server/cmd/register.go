package cmd

import "sync"

// Registry holds commands indexed by their names and aliases. A server has its own Registry when
// its Config.Commands is set, so that servers running in one process can each have their own
// commands; otherwise it uses the default Registry that Register, ByAlias and Commands work on.
type Registry struct {
	commands sync.Map
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry { return &Registry{} }

// defaultRegistry is the Registry of the package-level functions.
var defaultRegistry = NewRegistry()

// DefaultRegistry returns the Registry that Register, ByAlias and Commands work on.
func DefaultRegistry() *Registry { return defaultRegistry }

// Register registers a command with its name and all aliases that it has. Any command with the same name or
// aliases will be overwritten.
func (r *Registry) Register(command Command) {
	r.commands.Store(command.name, command)
	for _, alias := range command.aliases {
		r.commands.Store(alias, command)
	}
}

// ByAlias looks up a command by an alias. If found, the command and true are returned. If not, the returned
// command is nil and the bool is false.
func (r *Registry) ByAlias(alias string) (Command, bool) {
	command, ok := r.commands.Load(alias)
	if !ok {
		return Command{}, false
	}
	return command.(Command), ok
}

// Commands returns a map of all registered commands indexed by the alias they were registered with.
func (r *Registry) Commands() map[string]Command {
	cmd := make(map[string]Command)
	r.commands.Range(func(key, value any) bool {
		cmd[key.(string)] = value.(Command)
		return true
	})
	return cmd
}

// Register registers a command in the default Registry with its name and all aliases that it has. Any
// command with the same name or aliases will be overwritten.
func Register(command Command) { defaultRegistry.Register(command) }

// ByAlias looks up a command by an alias in the default Registry. If found, the command and true are
// returned. If not, the returned command is nil and the bool is false.
func ByAlias(alias string) (Command, bool) { return defaultRegistry.ByAlias(alias) }

// Commands returns a map of all commands registered in the default Registry indexed by the alias they
// were registered with.
func Commands() map[string]Command { return defaultRegistry.Commands() }
