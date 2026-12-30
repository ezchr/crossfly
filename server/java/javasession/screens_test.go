package javasession

import (
	"github.com/google/uuid"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/player/form"
	"github.com/df-mc/dragonfly/server/player/scoreboard"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/server"
	v778 "github.com/ezchr/go-mcjava/v778"
)

type screenMenu struct{ clicked chan string }

func (m screenMenu) Submit(_ form.Submitter, b form.Button, _ *world.Tx) { m.clicked <- b.Text }

// testScreens converts the pack CF_TEST_PACK with the game's pack CF_TEST_GAME_UI (neither can be in
// the repository) and shows its screens.
func testScreens(t *testing.T) *Screens {
	t.Helper()
	file, gameDir := os.Getenv("CF_TEST_PACK"), os.Getenv("CF_TEST_GAME_UI")
	if file == "" || gameDir == "" {
		t.Skip("CF_TEST_PACK and CF_TEST_GAME_UI not set")
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	pack, err := javapack.ReadSource(f, st.Size(), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	game, err := javapack.ReadDir(gameDir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	res, err := javapack.Convert(&javapack.Input{Packs: []*javapack.Source{pack}, DrawScreens: true, FormIcons: true, GameUI: game,
		JavaItem: JavaItemName, Want: func(string) bool { return false }})
	if err != nil || res.Draw == nil {
		t.Fatalf("no drawn screens: %v", err)
	}
	t.Logf("converted in %v, %d bytes", time.Since(start), len(res.Zip))
	markers, _ := javapack.HudOf([]*javapack.Source{pack})
	sc := &Screens{Draw: res.Draw, Side: res.Side, HUD: res.HudOverlay, HUDMarkers: markers, SideMarkers: res.SideMarkers}
	return sc
}

// waitFor returns the packets sent until one has the id.
func waitFor(t *testing.T, s *Session, id int32) []outPacket {
	t.Helper()
	var all []outPacket
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		all = append(all, s.take()...)
		for _, p := range all {
			if p.id == id {
				return all
			}
		}
	}
	t.Fatalf("no packet %#x", id)
	return nil
}

func body(ps []outPacket, id int32) string {
	for _, p := range ps {
		if p.id == id {
			return string(p.w.B)
		}
	}
	return ""
}

// A menu made for the pack is drawn; a click on a button runs it and closes the screen, and a client
// without the pack gets the plain dialog.
func TestDrawnMenu(t *testing.T) {
	sc := testScreens(t)
	_, _, s := testWorld(t)
	s.jp, s.packScreens = &server.Player{}, sc
	m := screenMenu{clicked: make(chan string, 1)}
	title := os.Getenv("CF_TEST_TITLE")
	f := form.NewMenu(m, title).WithBody("Body").WithButtons(form.NewButton("One", ""), form.NewButton("Two", ""), form.NewButton("Three", ""))

	s.SendForm(f)
	if b := body(waitFor(t, s, v778.ClientboundPlayShowDialog), v778.ClientboundPlayShowDialog); strings.Contains(b, drawAction) || !strings.Contains(b, "One") {
		t.Fatal("a client without the pack must get the plain dialog")
	}
	s.jp.Info.PacksLoaded = true
	s.SendForm(f)
	b := body(waitFor(t, s, v778.ClientboundPlayShowDialog), v778.ClientboundPlayShowDialog)
	if !strings.Contains(b, drawAction) {
		t.Fatal("the form was not drawn")
	}
	d := &s.txt().drawn
	d.mu.Lock()
	area := -1
	for i, h := range d.hits {
		if h.Button == 1 {
			area = i
		}
	}
	id := d.form
	d.mu.Unlock()
	if area < 0 {
		t.Fatalf("no click area for the second button: %+v", d.hits)
	}
	click := drawAction + strconv.Itoa(int(id)) + "/" + strconv.Itoa(area)
	s.handleClickAction(click, nil)
	select {
	case got := <-m.clicked:
		if got != "Two" {
			t.Fatalf("clicked %q", got)
		}
	default:
		t.Fatal("the click ran nothing")
	}
	if ps := s.take(); body(ps, v778.ClientboundPlayClearDialog) == "" && !has(ps, v778.ClientboundPlayClearDialog) {
		t.Fatal("the screen stayed open")
	}
	s.handleClickAction(click, nil)
	if len(m.clicked) != 0 {
		t.Fatal("a second click on a closed screen ran the button again")
	}
}

func has(ps []outPacket, id int32) bool {
	for _, p := range ps {
		if p.id == id {
			return true
		}
	}
	return false
}

// The sidebar is drawn as the pack draws it, sends only what changes, and goes with the scoreboard.
func TestDrawnSidebar(t *testing.T) {
	sc := testScreens(t)
	if sc.Side == nil {
		t.Skip("the pack leaves the sidebar alone")
	}
	s := fxTestSession()
	_, _, w := testWorld(t)
	s.log, s.ent = w.log, w.ent
	s.jp, s.packScreens = &server.Player{Info: server.ClientInfo{PacksLoaded: true}}, sc
	board := func(lines ...string) *scoreboard.Scoreboard {
		sb := scoreboard.New(os.Getenv("CF_TEST_SIDE_MARK") + "Title")
		for i, l := range lines {
			sb.Set(i, l)
		}
		return sb
	}
	s.SendScoreboard(board("a", "b", "c"))
	s.take()
	s.tickScreens()
	first := s.take()
	if !has(first, v778.ClientboundPlaySetObjective) || !strings.Contains(string(body(first, v778.ClientboundPlaySetObjective)), drawnObjective) {
		t.Fatalf("not drawn: %s", s.txt().side.why)
	}
	s.SendScoreboard(board("a", "b", "c"))
	s.take()
	s.tickScreens()
	if ps := s.take(); len(ps) != 0 {
		t.Errorf("the same sidebar sent %d packets", len(ps))
	}
	s.RemoveScoreboard()
	s.take()
	s.tickScreens()
	if ps := s.take(); len(ps) != 1 {
		t.Errorf("removing it sent %d packets", len(ps))
	}
}

// The size command opens the dialog, a choice is kept and used, and it is no command without drawn forms.
func TestMenuSize(t *testing.T) {
	_, _, s := testWorld(t)
	saved := map[uuid.UUID]bool{}
	sc := &Screens{Draw: &javapack.DrawAtlas{}, Command: "size",
		LoadOriginal: func(id uuid.UUID) (bool, bool) { v, ok := saved[id]; return v, ok },
		SaveOriginal: func(id uuid.UUID, v bool) { saved[id] = v }}
	s.jp, s.packScreens = &server.Player{}, sc
	if s.runSizeCommand("size") {
		t.Fatal("a command without the pack")
	}
	s.jp.Info.PacksLoaded = true
	s.take()
	if !s.runSizeCommand("size") || s.runSizeCommand("sizes") {
		t.Fatal("wrong command")
	}
	if b := body(s.take(), v778.ClientboundPlayShowDialog); !strings.Contains(b, "> Small size <") {
		t.Fatal("small is the size at first")
	}
	s.sizeClicked(sizeOriginal)
	if b := body(s.take(), v778.ClientboundPlayShowDialog); !strings.Contains(b, "> Original size <") || !saved[s.id] || !s.originalSize(sc) {
		t.Fatal("the choice was not taken")
	}
	s.txt().size.loaded = false // the next join
	if !s.originalSize(sc) {
		t.Fatal("the choice was not kept")
	}
	s.sizeClicked(sizeClose)
	if !has(s.take(), v778.ClientboundPlayClearDialog) {
		t.Fatal("the dialog stayed open")
	}
}
