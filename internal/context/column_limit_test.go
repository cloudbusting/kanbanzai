package context

import (
	"strings"
	"testing"
)

const limitedFlow = "config_version = 1\n[flow]\npull_order = [\"todo\"]\n" +
	"[[columns]]\nkey = \"todo\"\nfolder = \"1-open\"\nstarted = \"claimed\"\nnext = \"finish\"\n" +
	"[[columns]]\nkey = \"finishing\"\nlabel = \"Finishing\"\nfolder = \"1-open\"\ndoing = \"finish\"\nwip_limit = 2\n" +
	"[[columns]]\nkey = \"done\"\nfolder = \"10-done\"\nkind = \"done\"\n" +
	"[steps.finish]\ninto = \"done\"\nduring = \"finishing\"\nskill = \"y\"\n"

func TestContextNamesEachColumnLimit(t *testing.T) {
	text := Build(testProject(t, limitedFlow))
	want := "Column limits: Finishing holds at most 2 cards, counting every card in it whether or not a session holds " +
		"it: `kanbanzai move` refuses a card past that, so a card waits in the column before it, and `wip --next` " +
		"does not offer it, until one leaves (`--force --reason` passes it)."
	if !strings.Contains(text, want) {
		t.Errorf("context does not state the column limit:\n%s", text)
	}
}

func TestContextSaysNothingOfColumnLimitsWhenThereAreNone(t *testing.T) {
	if text := Build(testProject(t, contextConfig)); strings.Contains(text, "Column limits") {
		t.Errorf("a flow with no column limit mentions one:\n%s", text)
	}
}
