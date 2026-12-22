package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Deutsch erkennen: Umlaute, ß oder ein häufiges deutsches Wort.
var germanText = regexp.MustCompile(`[äöüÄÖÜß]|\b(?:nicht|kein|keine|keinen|oder|und|mit|ohne|ist|zu|bitte|fehlt|fehlen|gibt|nur|noch|nach|bei|von|der|die|das|den|dem|eine|einen|leer|Adresse|Datei|Schlüssel|Paket|Sender|Wecker|Ziel|Dienst|Zeichen|Antwort|Ort|Baustein|Bereich|Taste|Zeitzone|Uhrzeit|Klang|Ton|Mikrofon|Sprachassistent|Lautsprecher|Soundkarte|Sicherung|Kalender|Folge|Datum|Dauer|Umfang|Pfad|Eintrag|Signatur|Anzeige|Farbe|Leuchtring|Passwort|Seite|Kopfzeile|falsch\w*|unbekannt\w*|ungültig\w*|unerwartet\w*|nötig)\b`)

// Fehler mit deutschem Text, die nie die Oberfläche oder die API erreichen ("Datei: Text").
var untranslatedOK = map[string]string{
	"auth.go: kein Passwort auf stdin": "nur Kommandozeile (-set-password)",
}

// Jede Meldung, die die Oberfläche erreichen kann, gibt es auch englisch: fmt.Errorf und errors.New mit deutschem
// Text sind uiErrorf, sonst stehen sie oben mit Grund.
func TestMessagesTranslated(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// relsign (Signierwerkzeug; seine Fehler erreichen auch die Oberfläche über das Update): nur englisch
	rel, _ := filepath.Glob("../relsign/*.go")
	rel2, _ := filepath.Glob("../relsign/release/*.go")
	files = append(append(files, rel...), rel2...)
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			checkCall(t, fset, name, n)
			return true
		})
	}
}

// checkCall meldet fmt.Errorf/errors.New mit deutschem Text und uiErrorf mit deutschem englischem Text.
func checkCall(t *testing.T, fset *token.FileSet, file string, n ast.Node) {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return
	}
	arg := call.Args[0]
	if callName(call) == "http.Error" && len(call.Args) > 1 { // Antwort der API ohne Oberfläche: englisch
		arg = call.Args[1]
	}
	text, ok := stringArg(arg)
	if !ok || !germanText.MatchString(text) {
		return
	}
	if strings.HasPrefix(file, "../relsign/") {
		t.Errorf("%s: relsign ist englisch, Text ist deutsch: %q", fset.Position(call.Pos()), text)
		return
	}
	switch callName(call) {
	case "http.Error":
		t.Errorf("%s: API-Antwort ist englisch, Text ist deutsch: %q", fset.Position(call.Pos()), text)
	case "fmt.Errorf", "errors.New":
		if _, ok := untranslatedOK[file+": "+text]; !ok {
			t.Errorf("%s: ohne englische Fassung: %q", fset.Position(call.Pos()), text)
		}
	case "uiErrorf":
		t.Errorf("%s: englische Fassung ist deutsch: %q", fset.Position(call.Pos()), text)
	case "logf", "logErr", "logSave", "log.Printf", "log.Print", "log.Println", "log.Fatalf", "log.Fatal":
		t.Errorf("%s: Protokoll ist englisch, Text ist deutsch: %q", fset.Position(call.Pos()), text)
	}
}

func stringArg(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func callName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok {
			return pkg.Name + "." + fn.Sel.Name
		}
	}
	return ""
}

func TestOneLine(t *testing.T) {
	if got := oneLine("Erste Zeile.\n\nZweite  Zeile", 80); got != "Erste Zeile. Zweite Zeile" {
		t.Fatalf("%q", got)
	}
	if got := oneLine("äöüäöü", 4); got != "äöü…" {
		t.Fatalf("%q", got)
	}
}
