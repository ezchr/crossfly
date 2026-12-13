package javasession

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// TestEntityDataFieldsExist: every entity data field the session writes is in the tables of every
// client version, except the versionedFields, which at least the newest version has.
func TestEntityDataFieldsExist(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "entitydata.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	versioned := map[edField]bool{}
	for _, v := range versionedFields {
		versioned[v] = true
	}
	n := 0
	ast.Inspect(f, func(x ast.Node) bool {
		lit, ok := x.(*ast.CompositeLit)
		if !ok || len(lit.Elts) != 2 {
			return true
		}
		a, ok1 := lit.Elts[0].(*ast.BasicLit)
		b, ok2 := lit.Elts[1].(*ast.BasicLit)
		if !ok1 || !ok2 || a.Kind != token.STRING || b.Kind != token.STRING {
			return true
		}
		class, _ := strconv.Unquote(a.Value)
		field, _ := strconv.Unquote(b.Value)
		n++
		for _, v := range version.All {
			if versioned[edField{class, field}] && v != version.Newest {
				continue
			}
			if _, _, ok := v.EntityDataField(class, field); !ok {
				t.Errorf("%s has no entity data field %s.%s", v.Name, class, field)
			}
		}
		return true
	})
	if n < 100 {
		t.Fatalf("only %d fields found in entitydata.go", n)
	}
}

// rawEntityData matches an entity data entry written by hand: an index byte followed by a
// serializer id.
var rawEntityData = regexp.MustCompile(`\.Byte\([^)]*\)[^\n]*\n\s*\w+\.VarInt\(`)

// TestNoRawEntityDataIndexes fails when the session writes an entity data index or serializer as
// a number or a constant of its own: they move between versions (use an edField with dataEntry,
// dataHead or a mobData).
func TestNoRawEntityDataIndexes(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	n := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "entitydata.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			body := s[fn.Body.Pos()-f.FileStart : fn.Body.End()-f.FileStart]
			if !strings.Contains(body, "ClientboundPlaySetEntityData") && !strings.Contains(body, "*mobData") &&
				!strings.Contains(body, "dataEntry(") && !strings.Contains(body, "dataHead(") {
				continue
			}
			n++
			for _, m := range rawEntityData.FindAllString(body, -1) {
				t.Errorf("%s: %s: entity data written by hand: %q", name, fn.Name.Name, m)
			}
			if regexp.MustCompile(`\.(entry|byteVal|boolean|varInt|long|float|holder)\(\s*(byte\()?\d`).MatchString(body) {
				t.Errorf("%s: %s: an entity data index as a number", name, fn.Name.Name)
			}
		}
		if regexp.MustCompile(`(?m)^\s*dataType\w*\s*=`).MatchString(s) {
			t.Errorf("%s: a serializer id constant: use the version tables", name)
		}
		if regexp.MustCompile(`v77\d\.(Data[A-Z]\w*|Serializer[A-Z]\w*)|latest\.(Data[A-Z]\w*|Serializer[A-Z]\w*)`).MatchString(s) {
			t.Errorf("%s: an entity data index or serializer of one version: use an edField", name)
		}
	}
	if n < 20 {
		t.Fatalf("only %d entity data functions found", n)
	}
}

// TestZombieVillagerIndexPerVersion: 26.4 moved the zombie villager fields up by one (Zombie got
// DATA_FROSTBITE_CONVERSION_ID); the session writes each client its own index.
func TestZombieVillagerIndexPerVersion(t *testing.T) {
	for _, c := range []struct {
		v    *version.Version
		want byte
	}{{version.V776, 19}, {version.V777, 19}, {version.Newest, 20}} {
		var w wire.Writer
		d := mobData{w: &w, v: c.v}
		d.boolean(edZombieVillagerConverting, true)
		if len(w.B) != 3 || w.B[0] != c.want || int32(w.B[1]) != c.v.EntityDataSerializer("BOOLEAN") || w.B[2] != 1 {
			t.Errorf("%s: %x, want index %d", c.v.Name, w.B, c.want)
		}
	}
}
