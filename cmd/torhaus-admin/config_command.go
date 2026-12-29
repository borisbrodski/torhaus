package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"torhaus/internal/config"
)

// setTexts puts texts into torhaus.yaml, where an installation has one, so the
// file and the texts in force never tell two stories.
func setTexts(dir string, texts map[string]string) error {
	path := filepath.Join(dir, "torhaus.yaml")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	file, _ := config.Migrate(string(b), config.ReadTexts(dir))
	for at, text := range texts {
		if file, err = config.SetText(file, at, text); err != nil {
			return err
		}
	}
	if _, problems := config.Check([]byte(file)); problems != nil {
		return fmt.Errorf("torhaus.yaml line %d: %s", problems[0].Line, problems[0].Message)
	}
	if file == string(b) {
		return nil
	}
	return config.WriteFile(path, []byte(file))
}

// configCommand is the installer's way to torhaus.yaml, with the same check as
// the page: torhaus-admin config write|check|set -conf DIR [PLACE FILE].
//
//	write  makes the first file where there is none, converts an old one, checks
//	       it, and writes config.env and the other files made from it
//	check  only says what is wrong
//	set    puts a text (constitution, agents.worker.prompt) from a file into it,
//	       or a word (admin.actions open)
func configCommand(args []string) int {
	if len(args) == 0 {
		args = []string{""}
	}
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	dir := fs.String("conf", filepath.Join(home, ".config", "torhaus"), "the installation's settings folder")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	path := filepath.Join(*dir, "torhaus.yaml")
	fail := func(err error) int { fmt.Fprintln(os.Stderr, "torhaus.yaml: "+err.Error()); return 1 }
	switch args[0] {
	case "write", "check":
		b, err := os.ReadFile(path)
		text, fresh := string(b), false
		if errors.Is(err, os.ErrNotExist) {
			env, _ := os.ReadFile(filepath.Join(*dir, "config.env"))
			text, fresh = config.First(config.ReadEnv(string(env)), config.ReadTexts(*dir)), true
		} else if err != nil {
			return fail(err)
		}
		now, converted := config.Migrate(text, config.ReadTexts(*dir))
		c, problems := config.Check([]byte(now))
		for _, p := range problems {
			fmt.Fprintf(os.Stderr, "torhaus.yaml line %d: %s %s\n", p.Line, p.Path, p.Message)
		}
		if c == nil {
			return 1
		}
		if args[0] == "check" {
			return 0
		}
		if converted {
			if err := (&settings{conf: *dir}).keep(b); err != nil {
				return fail(err)
			}
			fmt.Println("converted to today's form; the old file is in config-versions")
		}
		if fresh || converted {
			if err := config.WriteFile(path, []byte(now)); err != nil {
				return fail(err)
			}
		}
		changed, err := c.Write(*dir)
		if err != nil {
			return fail(err)
		}
		if len(changed) > 0 {
			fmt.Println("written: " + strings.Join(changed, ", "))
		}
		return 0
	case "set":
		if fs.NArg() != 2 {
			fmt.Fprintln(os.Stderr, "config set -conf DIR PLACE FILE|VALUE")
			return 2
		}
		value, err := fs.Arg(1), error(nil)
		if _, text := config.Texts[fs.Arg(0)]; text {
			var b []byte
			b, err = os.ReadFile(value)
			value = string(b)
		}
		if err == nil {
			err = setTexts(*dir, map[string]string{fs.Arg(0): value})
		}
		if err != nil {
			return fail(err)
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "torhaus-admin config write|check|set -conf DIR")
	return 2
}
