package javasession

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// versionedWriters are the packets whose bodies differ between the Java versions the session
// speaks and that go-mcjava writes for any of them: a function that queues one must build it with
// one of these calls, not by hand.
var versionedWriters = map[string][]string{
	"ClientboundPlayLogin":              {"writeSpawnInfo("},
	"ClientboundPlayRespawn":            {"writeSpawnInfo("},
	"ClientboundPlayEntityPositionSync": {"play.EntityPositionSync(", "play.SteppedPath("},
	"ClientboundPlayMoveEntityPos":      {"play.MoveEntityPos("},
	"ClientboundPlayMoveEntityPosRot":   {"play.MoveEntityPosRot("},
	"ClientboundPlayMoveEntityRot":      {"play.MoveEntityRot("},
	"ClientboundPlayLevelParticles":     {"play.LevelParticles("},
	"ClientboundPlayOpenSignEditor":     {"play.OpenSignEditor("},
	"ClientboundPlayAnimate":            {"play.Animate("},
	"ClientboundPlaySwingAnimation":     {"play.Swing("},
	"ClientboundPlayTransfer":           {"play.Transfer("},
	"ClientboundConfigurationTransfer":  {"play.Transfer("},
	"ClientboundPlayCommands":           {".encode(w, s.ver)"},
	"ClientboundPlayExplode":            {"play.Explode("},
	"ClientboundPlayAddEntityMotion":    {"play.AddEntityMotion("},
}

// TestNoHandWrittenVersionedPackets fails when a function queues a packet of versionedWriters
// without the go-mcjava writer for it (the session's own wrappers named there count).
func TestNoHandWrittenVersionedPackets(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			body := string(src[fset.Position(fn.Body.Pos()).Offset:fset.Position(fn.Body.End()).Offset])
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "v778" {
					return true
				}
				want, ok := versionedWriters[sel.Sel.Name]
				if !ok {
					return true
				}
				checked++
				for _, w := range want {
					if strings.Contains(body, w) {
						return true
					}
				}
				t.Errorf("%s: %s builds %s by hand; use %s", fset.Position(sel.Pos()), fn.Name.Name, sel.Sel.Name, strings.Join(want, " or "))
				return true
			})
		}
	}
	if checked == 0 {
		t.Fatal("no versioned packets found: the check is not looking at the session's files")
	}
}
