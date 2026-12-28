package cli

// `forma config` lists, sets and checks what a person can set for Forma on
// this machine.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/settings"
)

// person returns where a person can be asked, or nil when nobody is there.
// Tests replace it.
var person = func() io.Reader {
	if terminal(os.Stdin) && terminal(os.Stderr) {
		return os.Stdin
	}
	return nil
}

func runConfig(args []string, out, errw io.Writer) int {
	set := newFlags("config", "list | set <name> <value> | unset <name> | check", errw)
	asJSON := set.Bool("json", false, "list and check: print one JSON document")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nSettings are in config.toml of Forma's home; an environment variable overrides it.")
		fmt.Fprintln(errw, "unset returns a setting to its default by removing its line.")
		fmt.Fprintln(errw, "Exit codes: 0 done, 1 a value is refused or the file cannot be used, 2 bad usage,")
		fmt.Fprintln(errw, "4 the setting widens what a run may do and there is no person at a terminal.")
	}
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) == 0 || !(pos[0] == "set" && len(pos) == 3 && !*asJSON || pos[0] == "unset" && len(pos) == 2 && !*asJSON || (pos[0] == "list" || pos[0] == "check") && len(pos) == 1) {
		set.Usage()
		return ExitUsage
	}
	// A file that cannot be used is exit 1: 2 says the command line is wrong.
	refused := func(err error) int {
		fmt.Fprintf(errw, "forma: %v; nothing was changed\n", err)
		return ExitProblems
	}
	h, err := project.DefaultHome()
	if err != nil {
		return refused(err)
	}
	switch pos[0] {
	case "list":
		listing, err := settings.List(h.Dir)
		if err != nil {
			return refused(err)
		}
		if *asJSON {
			return writeJSON(out, errw, listing, ExitOK)
		}
		fmt.Fprintln(out, "file:", listing.File)
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tVALUE\tSOURCE\tDEFAULT\tWIDENS\tALLOWED")
		for _, e := range listing.Settings {
			widens := "no"
			if e.Widens {
				widens = "yes"
			}
			source := e.Source
			switch source {
			case "env":
				source += " " + e.Env
			case "installed":
				source += " " + e.InstalledEnv
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Name, plain(e.Value), source, plain(e.Default), widens, e.Allowed)
		}
		if err := w.Flush(); err != nil {
			return refused(err)
		}
		return ExitOK
	case "check":
		report, err := settings.Check(h.Dir)
		if err != nil {
			return refused(err)
		}
		code := ExitOK
		if len(report.Problems) > 0 {
			code = ExitProblems
		}
		if *asJSON {
			return writeJSON(out, errw, report, code)
		}
		for _, p := range report.Problems {
			fmt.Fprintf(out, "refused (%s): %s\n", p.Source, p.Problem)
		}
		for _, name := range report.Unknown {
			fmt.Fprintf(out, "not a setting, left alone: %s\n", name)
		}
		if code == ExitOK {
			fmt.Fprintln(out, "the settings are sound")
		}
		return code
	}
	var change settings.Change
	inFile := true
	if pos[0] == "unset" {
		change, inFile, err = settings.Unset(h.Dir, pos[1])
	} else {
		change, err = settings.Prepare(h.Dir, pos[1], pos[2])
	}
	if err != nil {
		return refused(err)
	}
	if !inFile {
		fmt.Fprintf(out, "%s is not set in %s; nothing was changed\n", change.Name, settings.Path(h.Dir))
		return ExitOK
	}
	// What a person types to make the change, and what they are asked.
	words, question := "", ""
	if pos[0] == "unset" {
		words, question = "unset "+change.Name, fmt.Sprintf("Remove the line %q, with any comment on it?", change.Line)
	} else {
		words = "set " + change.Name + " " + shellWord(change.Value)
		question = fmt.Sprintf("Set it to %q?", change.Value)
	}
	if change.Widens != "" {
		in := person()
		if in == nil {
			fmt.Fprintf(errw, "forma: %s widens what a run may do (%s), so only a person at a terminal sets it; nothing was changed.\n"+
				"Ask the person to run, in a terminal: forma config %s\n", change.Name, change.Widens, words)
			return ExitWaiting
		}
		fmt.Fprintf(errw, "%s widens what a run may do: %s.\n%s Type yes: ", change.Name, change.Widens, question)
		answer, _ := bufio.NewReader(in).ReadString('\n')
		if strings.TrimSpace(answer) != "yes" {
			fmt.Fprintln(errw, "forma: not agreed; nothing was changed")
			return ExitProblems
		}
	}
	path, err := change.Write()
	if err != nil {
		return refused(err)
	}
	if pos[0] == "unset" {
		fmt.Fprintf(out, "unset %s in %s\nremoved the line, with any comment on it: %s\n", change.Name, path, plain(change.Line))
	} else {
		fmt.Fprintf(out, "set %s = %s in %s\n", change.Name, plain(change.Value), path)
	}
	if change.Overridden != "" {
		fmt.Fprintf(errw, "forma: %s is set and wins over the file\n", change.Overridden)
	}
	return ExitOK
}

// plain is a value as a table shows it.
func plain(value string) string {
	if value == "" {
		return "-"
	}
	if strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(value)
	}
	return value
}

// shellWord is a value as a person can type it.
func shellWord(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\"'\\$`&|;<>()*?[]{}#!~") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func writeJSON(out, errw io.Writer, document any, code int) int {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(document); err != nil {
		return fail(errw, err)
	}
	return code
}
