package api

import (
	"slices"
	"strings"
	"testing"
)

// GitHub's zip puts "_" where the job's name has a slash: a job named
// "stale / stale" is the directory "stale _ stale/" and the file
// "1_stale _ stale.txt" (cli/cli run 49707145786). A job called by a reusable
// workflow is named "<caller> / <job>", so looking for the name with the
// slash dropped finds nothing and the log comes back without step names.
func TestASlashInAJobNameIsAnUnderscoreInItsZipEntry(t *testing.T) {
	t.Parallel()

	got := logFileNames("stale / stale")
	if len(got) == 0 || got[0] != "stale _ stale" {
		t.Errorf("logFileNames = %q, want %q first", got, "stale _ stale")
	}
}

// Archives made before the server started writing "_" dropped the slash
// instead, which is the form gh looks for. A run whose archive is still in
// that form would lose its step names if only the new form were tried.
func TestASlashInAJobNameMayHaveBeenDroppedFromItsZipEntry(t *testing.T) {
	t.Parallel()

	if got := logFileNames("build / test"); !slices.Contains(got, "build  test") {
		t.Errorf("logFileNames = %q, want it to include %q", got, "build  test")
	}
}

// The server trims the name before it names the directory. A job whose name
// was written with a space around it -- or one left behind by a dropped
// character -- would otherwise be looked for under a name no entry carries.
func TestSpaceAroundAJobNameIsNotInItsZipEntry(t *testing.T) {
	t.Parallel()

	if got := logFileNames(" build "); !slices.Equal(got, []string{"build"}) {
		t.Errorf("logFileNames = %q, want only %q", got, "build")
	}
}

// What a current archive does with a colon has not been checked, so a colon
// is looked for both ways: Windows cannot have one in a path, and the server
// either replaces it or drops it.
func TestAColonInAJobNameIsLookedForReplacedAndDropped(t *testing.T) {
	t.Parallel()

	got := logFileNames("build: linux")
	for _, want := range []string{"build_ linux", "build linux"} {
		if !slices.Contains(got, want) {
			t.Errorf("logFileNames = %q, want it to include %q", got, want)
		}
	}
}

// A name with nothing to replace has one spelling. Listing it once per
// combination would search the archive again for nothing.
func TestANameWithNothingToReplaceHasOneSpelling(t *testing.T) {
	t.Parallel()

	if got := logFileNames("build"); !slices.Equal(got, []string{"build"}) {
		t.Errorf("logFileNames = %q, want only %q", got, "build")
	}
}

// The server truncates at 90 UTF-16 code units, not 90 bytes and not 90 runes.
// A name of multi-byte characters is cut in a place neither of the other two
// counts would pick, and a name cut in the wrong place matches nothing.
func TestALongJobNameIsCutWhereTheServerCutsIt(t *testing.T) {
	t.Parallel()

	// Each of these is one rune, three bytes, and one UTF-16 code unit.
	name := strings.Repeat("あ", 100)
	got := logFileNames(name)[0]
	if got != strings.Repeat("あ", 90) {
		t.Errorf("logFileName cut to %d characters, want 90", len([]rune(got)))
	}
}

// An emoji is two UTF-16 code units, so 50 of them already exceed the limit
// even though they are 50 runes. Counting runes would leave the name uncut and
// matching nothing.
func TestAnEmojiCountsTwiceTowardTheLimit(t *testing.T) {
	t.Parallel()

	name := strings.Repeat("😅", 50)
	got := logFileNames(name)[0]
	if len([]rune(got)) != 45 {
		t.Errorf("logFileName kept %d runes, want 45", len([]rune(got)))
	}
}

// Handing an escape character to the screen lets the log repaint the
// terminal, so every C0 and C1 control turns into caret notation -- which is
// what gh hands the cli backend, so both backends show the same text.
func TestAnEscapeInTheLogCannotReachTheScreen(t *testing.T) {
	t.Parallel()

	if got := sanitizeControls("\x1b[2Kerased"); got != "^[[2Kerased" {
		t.Errorf("sanitizeControls = %q", got)
	}
}

// The runner colours every command it echoes. In caret notation that is
// "^[[36;1m" on every such line, noise to whoever reads the log, so a colour
// code goes altogether -- the cli backend drops it the same way.
func TestAColourCodeIsDropped(t *testing.T) {
	t.Parallel()

	if got := sanitizeControls("\x1b[36;1mgo test ./...\x1b[0m"); got != "go test ./..." {
		t.Errorf("sanitizeControls = %q", got)
	}
}

// U+009B is the C1 control that means what the two-character escape means, and
// a terminal acts on it the same way. Mapping it by the arithmetic the C0
// range uses would hand it straight back.
func TestTheC1FormOfTheEscapeIsNeutralisedToo(t *testing.T) {
	t.Parallel()

	if got := sanitizeControls("\u009b[31mFAIL"); got != "^[[31mFAIL" {
		t.Errorf("sanitizeControls = %q", got)
	}
}

// Delete is a control character Go names as one, and gh does not rewrite it.
// Rewriting it here would put a "^" on a screen the cli backend leaves clean.
func TestDeleteIsLeftAloneTheWayGhLeavesIt(t *testing.T) {
	t.Parallel()

	if got := sanitizeControls("a\u007fb"); got != "a\u007fb" {
		t.Errorf("sanitizeControls = %q", got)
	}
}

// A tab is how the runner lines up test output. Turning it into caret notation
// would break every table in a log.
func TestATabSurvivesSanitizing(t *testing.T) {
	t.Parallel()

	if got := sanitizeControls("ok\tgithub.com/kukv/octoscope\t0.4s"); got != "ok\tgithub.com/kukv/octoscope\t0.4s" {
		t.Errorf("sanitizeControls = %q", got)
	}
}
