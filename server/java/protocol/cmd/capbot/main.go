// capbot joins a vanilla server of any version as an offline player, with packet ids read from
// that version's packets.json report, and stays a few seconds in play. It is the client side of
// a vanilla join capture (tools/pktcapall in front of the server) for a version before its vNNN
// package exists. It speaks the 26.4 (778) login: setup_compression only announces the
// threshold, and compression starts after login_acknowledged when login_finished's options say so.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/java/protocol/wire"
)

var noPacks bool

// cmds are commands sent in play, one every half second from the third second on; the
// container_set_slot bodies the server answers with are printed as "SETSLOT <hex>".
var cmds []string

var ids = map[string]map[string]map[string]int32{} // state -> direction -> name -> id

func id(state, dir, name string) int32 {
	v, ok := ids[state][dir]["minecraft:"+name]
	if !ok {
		log.Fatalf("no %s %s %s in packets.json", state, dir, name)
	}
	return v
}

func main() {
	addr := flag.String("addr", "127.0.0.1:25674", "server")
	name := flag.String("name", "Capture", "player name")
	packets := flag.String("packets", "", "packets.json of the server's version")
	protocol := flag.Int("protocol", 778, "protocol number")
	gameVersion := flag.String("version", "26.4", "core pack version for select_known_packs")
	secs := flag.Int("secs", 15, "seconds to stay in play")
	flag.BoolVar(&noPacks, "nopacks", false, "report no known packs (the server then sends every registry entry with its data)")
	cmdFile := flag.String("cmds", "", "file of commands (without /) to send in play, one a line")
	flag.Parse()
	if *cmdFile != "" {
		b, err := os.ReadFile(*cmdFile)
		if err != nil {
			log.Fatal(err)
		}
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				cmds = append(cmds, l)
			}
		}
	}

	raw, err := os.ReadFile(*packets)
	if err != nil {
		log.Fatal(err)
	}
	var rep map[string]map[string]map[string]struct {
		ID int32 `json:"protocol_id"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil {
		log.Fatal(err)
	}
	for st, dirs := range rep {
		ids[st] = map[string]map[string]int32{}
		for d, ps := range dirs {
			ids[st][d] = map[string]int32{}
			for n, p := range ps {
				ids[st][d][n] = p.ID
			}
		}
	}
	if err := run(*addr, *name, int32(*protocol), *gameVersion, *secs); err != nil {
		log.Fatal(err)
	}
}

func run(addr, name string, protocol int32, gameVersion string, secs int) error {
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	c := wire.NewConn(nc)
	defer c.Close()
	host, port, _ := net.SplitHostPort(addr)
	var p int
	fmt.Sscan(port, &p)
	var w wire.Writer
	w.VarInt(protocol)
	w.String(host)
	w.Uint16(uint16(p))
	w.VarInt(2)
	c.WritePacket(id("handshake", "serverbound", "intention"), w.B)
	w.Reset()
	w.String(name)
	w.UUID([16]byte{})
	if err := c.Send(id("login", "serverbound", "hello"), w.B); err != nil {
		return err
	}
	threshold := -1
	for done := false; !done; {
		pid, body, err := c.ReadPacket()
		if err != nil {
			return fmt.Errorf("login: %w", err)
		}
		r := wire.NewReader(body)
		switch pid {
		case id("login", "clientbound", "setup_compression"):
			threshold = int(r.VarInt())
		case id("login", "clientbound", "login_finished"):
			r.UUID()
			r.String(16)
			for n := r.VarInt(); n > 0; n-- { // properties
				r.String(64)
				r.String(32767)
				if r.Bool() {
					r.String(1024)
				}
			}
			r.UUID() // session id
			opts := r.Byte()
			c.Send(id("login", "serverbound", "login_acknowledged"), nil)
			if opts&2 != 0 {
				c.SetThreshold(threshold)
			}
			done = true
		case id("login", "clientbound", "login_disconnect"):
			return fmt.Errorf("kicked at login: %s", r.String(262144))
		default:
			return fmt.Errorf("login: unexpected packet %#x", pid)
		}
	}
	w.Reset()
	w.String("en_us")
	w.Int8(8)
	w.VarInt(0)
	w.Bool(true)
	w.Byte(0x7f)
	w.VarInt(1)
	w.Bool(false)
	w.Bool(true)
	w.VarInt(0)
	c.Send(id("configuration", "serverbound", "client_information"), w.B)
	for done := false; !done; {
		pid, body, err := c.ReadPacket()
		if err != nil {
			return fmt.Errorf("configuration: %w", err)
		}
		switch pid {
		case id("configuration", "clientbound", "select_known_packs"):
			w.Reset()
			if noPacks {
				w.VarInt(0)
			} else {
				w.VarInt(1)
				w.String("minecraft")
				w.String("core")
				w.String(gameVersion)
			}
			c.Send(id("configuration", "serverbound", "select_known_packs"), w.B)
		case id("configuration", "clientbound", "keep_alive"):
			c.Send(id("configuration", "serverbound", "keep_alive"), body)
		case id("configuration", "clientbound", "ping"):
			c.Send(id("configuration", "serverbound", "pong"), body)
		case id("configuration", "clientbound", "finish_configuration"):
			c.Send(id("configuration", "serverbound", "finish_configuration"), nil)
			done = true
		case id("configuration", "clientbound", "disconnect"):
			return fmt.Errorf("kicked in configuration")
		}
	}
	log.Printf("%s: in play", name)
	end := time.Now().Add(time.Duration(secs) * time.Second)
	nc.SetReadDeadline(end)
	next, sent := time.Now().Add(3*time.Second), 0
	for {
		if sent < len(cmds) && time.Now().After(next) {
			w.Reset()
			w.String(cmds[sent])
			c.Send(id("play", "serverbound", "chat_command"), w.B)
			sent++
			next = time.Now().Add(500 * time.Millisecond)
		}
		pid, body, err := c.ReadPacket()
		if err != nil {
			if time.Now().After(end) {
				return nil
			}
			return fmt.Errorf("play: %w", err)
		}
		switch pid {
		case id("play", "clientbound", "player_position"):
			r := wire.NewReader(body)
			w.Reset()
			w.VarInt(r.VarInt())
			x, y, z := r.Float64(), r.Float64(), r.Float64()
			r.Float64() // velocity
			r.Float64()
			r.Float64()
			yaw, pitch := r.Float32(), r.Float32()
			w.Float64(x)
			w.Float64(y)
			w.Float64(z)
			w.Float32(yaw)
			w.Float32(pitch)
			c.Send(id("play", "serverbound", "accept_teleportation"), w.B)
		case id("play", "clientbound", "keep_alive"):
			c.Send(id("play", "serverbound", "keep_alive"), body)
		case id("play", "clientbound", "chunk_batch_finished"):
			w.Reset()
			w.Float32(9)
			c.Send(id("play", "serverbound", "chunk_batch_received"), w.B)
		case id("play", "clientbound", "container_set_slot"):
			fmt.Printf("SETSLOT %x\n", body)
		case id("play", "clientbound", "disconnect"):
			return fmt.Errorf("kicked in play")
		}
	}
}
