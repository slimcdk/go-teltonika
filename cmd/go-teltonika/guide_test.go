package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var update = flag.Bool("update", false, "write the commands into docs/cli.md")

// The part of docs/cli.md between these lines is written from the commands themselves.
const (
	guideFile  = "../../docs/cli.md"
	guideBegin = "<!-- The commands. After a change: go test ./cmd/go-teltonika -run TestGuide -update -->\n"
	guideEnd   = "<!-- The end of the commands. -->\n"
)

func TestGuideHasEveryCommand(t *testing.T) {
	b, err := os.ReadFile(guideFile)
	if err != nil {
		t.Fatal(err)
	}
	guide := strings.ReplaceAll(string(b), "\r\n", "\n") // git writes it so on Windows
	before, rest, begins := strings.Cut(guide, guideBegin)
	_, after, ends := strings.Cut(rest, guideEnd)
	if !begins || !ends {
		t.Fatalf("%s lacks the lines around the commands", guideFile)
	}
	want := before + guideBegin + commandsAsMarkdown(newRoot(&app{stdout: io.Discard, stderr: io.Discard})) + guideEnd + after
	if guide == want {
		return
	}
	if !*update {
		t.Fatalf("%s is not up to date: run go test ./cmd/go-teltonika -run TestGuide -update", guideFile)
	}
	if err := os.WriteFile(guideFile, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Whoever reads --help or the guide gets an explanation and an example of every command.
func TestEveryCommandIsExplained(t *testing.T) {
	for _, c := range runnable(newRoot(&app{stdout: io.Discard, stderr: io.Discard})) {
		if c.Long == "" || !strings.Contains(c.Example, c.CommandPath()) {
			t.Errorf("%s has no explanation, or no example of its own", c.CommandPath())
		}
	}
}

// runnable returns the commands that do something, below c and in the order of --help.
func runnable(c *cobra.Command) []*cobra.Command {
	var all []*cobra.Command
	for _, group := range c.Groups() {
		for _, sub := range c.Commands() {
			if sub.GroupID == group.ID {
				all = append(all, runnable(sub)...)
			}
		}
	}
	if len(c.Groups()) == 0 {
		for _, sub := range c.Commands() {
			all = append(all, runnable(sub)...)
		}
	}
	if c.Runnable() {
		all = append(all, c)
	}
	return all
}

func commandsAsMarkdown(root *cobra.Command) string {
	var b strings.Builder
	commands := runnable(root)
	b.WriteString("\n| Command | |\n|---|---|\n")
	for _, c := range commands {
		name := strings.TrimPrefix(c.CommandPath(), root.Name()+" ")
		fmt.Fprintf(&b, "| [`%s`](#%s) | %s |\n", name, anchor(name), c.Short)
	}
	b.WriteString("\nEvery command takes these options. `--token` and `--base-url` are for RMS and mean nothing to `device`:\n\n")
	writeOptions(&b, root.PersistentFlags())
	b.WriteString("| `-h`, `--help` | show what the command does, its options and examples |\n")

	group := ""
	for _, c := range commands {
		top := c
		for top.Parent() != root {
			top = top.Parent()
		}
		if top.GroupID != group {
			group = top.GroupID
			for _, g := range root.Groups() {
				if g.ID == group {
					fmt.Fprintf(&b, "\n## %s\n", strings.TrimSuffix(g.Title, ":"))
				}
			}
			if top != c && top.Long != "" {
				fmt.Fprintf(&b, "\n%s\n\n", explanation(top))
				writeOptions(&b, top.PersistentFlags())
			}
		}
		example := "```sh\n" + strings.ReplaceAll(strings.TrimPrefix(c.Example, "  "), "\n  ", "\n") + "\n```\n"
		fmt.Fprintf(&b, "\n### `%s`\n\n%s\n\n", strings.TrimPrefix(c.CommandPath(), root.Name()+" "), explanation(c))
		if options := c.LocalNonPersistentFlags(); options.HasAvailableFlags() || strings.Contains(c.Use, " ") {
			c.InheritedFlags() // or UseLine leaves [flags] out, unlike --help
			fmt.Fprintf(&b, "```sh\n%s\n```\n\n", c.UseLine())
			if options.HasAvailableFlags() {
				writeOptions(&b, options)
				b.WriteString("\n")
			}
			b.WriteString("For example:\n\n")
		}
		b.WriteString(example)
	}
	return b.String() + "\n"
}

// explanation is a command's own, which begins with its name.
func explanation(c *cobra.Command) string {
	return strings.Replace(c.Long, c.Name()+" ", "`"+c.Name()+"` ", 1)
}

func writeOptions(b *strings.Builder, flags *pflag.FlagSet) {
	b.WriteString("| Option | |\n|---|---|\n")
	flags.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		value, usage := pflag.UnquoteUsage(f)
		option := "`--" + strings.TrimSpace(f.Name+" "+value) + "`"
		if f.Shorthand != "" {
			option = "`-" + f.Shorthand + "`, " + option
		}
		if f.DefValue != "" && f.DefValue != "0" && f.DefValue != "false" && f.DefValue != "[]" {
			usage += " (default " + strings.TrimSuffix(f.DefValue, "0s") + ")"
		}
		fmt.Fprintf(b, "| %s | %s |\n", option, usage)
	})
}

// anchor is the link that GitHub gives a heading: lower case, and - for a space.
func anchor(heading string) string { return strings.ReplaceAll(strings.ToLower(heading), " ", "-") }
