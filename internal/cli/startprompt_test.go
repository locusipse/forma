package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPromptIsKeptByteForByte(t *testing.T) {
	text := "one\r\ntwo 日本\r\n  no last newline"
	file := filepath.Join(t.TempDir(), "p")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, s := range []promptSource{
		{file: file, terminal: true},
		{stdin: strings.NewReader(text)},
		{words: []string{"-"}, stdin: strings.NewReader(text), terminal: true},
	} {
		got, err := s.prompt()
		if err != nil || string(got) != text {
			t.Errorf("%+v: %q %v", s, got, err)
		}
	}
	got, err := promptSource{words: []string{"a", " b "}, stdin: strings.NewReader("not read")}.prompt()
	if err != nil || string(got) != "a  b " {
		t.Errorf("%q %v", got, err)
	}
}

func TestTwoPromptsOrNoneAreRefused(t *testing.T) {
	for _, s := range []promptSource{
		{file: "f", words: []string{"a"}},
		{words: []string{"-", "a"}},
		{words: []string{"-", "-"}},
	} {
		if _, err := s.prompt(); !errors.Is(err, errPromptSources) {
			t.Error(s.words, err)
		}
	}
	if _, err := (promptSource{terminal: true}).prompt(); !errors.Is(err, errPromptSources) {
		t.Error(err)
	}
}

func TestAPromptIntakeCannotReadIsRefused(t *testing.T) {
	for _, c := range []struct {
		text string
		fits bool
	}{
		{strings.Repeat("a", 90000), true},
		{strings.Repeat("a", 100001), false},
		// Short, and long as intake sends it: each line and quote costs more.
		{strings.Repeat("\n", 5000) + "x", false},
		{strings.Repeat(`"`, 30000), false},
		{strings.Repeat("<", 60000), true},
		{"a\x00", false},
		{"\xff", false},
		{" \n", false},
	} {
		_, err := promptSource{stdin: strings.NewReader(c.text)}.prompt()
		if (err == nil) != c.fits {
			t.Error(len(c.text), err)
		}
	}
}

// The size a prompt may have is under what intake sends in one turn.
func TestThePromptLimitIsUnderIntakes(t *testing.T) {
	script, err := os.ReadFile("../../loops/intake/intake/intake.lua")
	if err != nil || !strings.Contains(string(script), "local MAX_REQUEST_BYTES = 150000\n") || maxPromptSent >= 150000 {
		t.Error("intake's limit is another one now: see maxPromptSent", err)
	}
}

// The limit of the run that is shown is said where the run screen has room: as
// a model starts to work, and when the screen is closed.
func TestTheRunScreenSaysTheLimitOfTheRunThatIsShown(t *testing.T) {
	var out strings.Builder
	progress, lasts := tellLimit(&out, []byte(`{"options":{"max_cost_usd":10}}`), true, true, 2)
	if !strings.HasSuffix(progress, "; the run costs at most 10.00 USD") || !strings.HasPrefix(lasts, "It costs at most 10.00 USD. ") ||
		strings.Contains(out.String()+progress+lasts, "at most 2.00") {
		t.Error(progress, lasts, out.String())
	}
	out.Reset()
	progress, lasts = tellLimit(&out, []byte(`{}`), true, true, 2)
	if progress != intakeCommand.progress || lasts != intakeCommand.lasts || !strings.Contains(out.String(), "keeps the limit") {
		t.Error(progress, lasts, out.String())
	}
}
