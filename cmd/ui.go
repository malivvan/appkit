//go:build !android

// Package ui renders appkit's terminal output with ANSI styling. Styling is
// enabled only when stdout is a color-capable terminal and NO_COLOR is not set;
// otherwise every helper degrades to plain text so piped/CI output stays clean.
package main

import (
	"fmt"
	"os"
	"strings"
)

var enabled = detect()

func detect() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" {
		return true
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func wrap(code, s string) string {
	if !enabled || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// Color/style helpers.
func Bold(s string) string    { return wrap("1", s) }
func Dim(s string) string     { return wrap("2", s) }
func Red(s string) string     { return wrap("31", s) }
func Green(s string) string   { return wrap("32", s) }
func Yellow(s string) string  { return wrap("33", s) }
func Blue(s string) string    { return wrap("34", s) }
func Magenta(s string) string { return wrap("35", s) }
func Cyan(s string) string    { return wrap("36", s) }
func Gray(s string) string    { return wrap("90", s) }

// Symbols (already colored).
func OK() string      { return Green("✓") }
func Fail() string    { return Red("✗") }
func WarnSym() string { return Yellow("!") }
func StepSym() string { return Cyan("▸") }
func Dot() string     { return Gray("•") }

// Section prints a bold, cyan-marked heading.
func Section(title string) {
	fmt.Printf("\n%s %s\n", Cyan("▍"), Bold(title))
}

// Step prints an indented action line.
func Step(msg string) {
	fmt.Printf("  %s %s\n", StepSym(), msg)
}

// Success prints an indented success line.
func Success(msg string) {
	fmt.Printf("  %s %s\n", OK(), msg)
}

// Failure prints an indented failure line.
func Failure(msg string) {
	fmt.Printf("  %s %s\n", Fail(), msg)
}

// Warning prints an indented warning line.
func Warning(msg string) {
	fmt.Printf("  %s %s\n", WarnSym(), msg)
}

// Info prints an indented informational bullet.
func Info(msg string) {
	fmt.Printf("  %s %s\n", Dot(), msg)
}

// Detail prints a dimmed sub-line (e.g. a fix hint).
func Detail(msg string) {
	fmt.Printf("      %s %s\n", Gray("↳"), Dim(msg))
}

// Banner prints the compact appkit brand line.
func Banner(subtitle string) {
	fmt.Printf("%s %s %s\n", Magenta("◆"), Bold("appkit"), Gray(subtitle))
}

// Printf and Print forward to fmt (used to keep call sites consistent).
func Printf(format string, a ...any) { fmt.Printf(format, a...) }
func Print(a ...any)                 { fmt.Println(a...) }

// Errorf writes a styled error line to stderr.
func Errorf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", Fail(), fmt.Sprintf(format, a...))
}

// Box prints a rounded summary box. Lines may contain ANSI styling; visible
// widths are measured ignoring escape sequences.
func Box(title string, lines ...string) {
	width := visibleLen(title)
	for _, l := range lines {
		if n := visibleLen(l); n > width {
			width = n
		}
	}
	top := Cyan("╭" + strings.Repeat("─", width+2) + "╮")
	bottom := Cyan("╰" + strings.Repeat("─", width+2) + "╯")
	fmt.Printf("  %s\n", top)
	fmt.Printf("  %s %s %s\n", Cyan("│"), pad(Bold(title), width), Cyan("│"))
	for _, l := range lines {
		fmt.Printf("  %s %s %s\n", Cyan("│"), pad(l, width), Cyan("│"))
	}
	fmt.Printf("  %s\n", bottom)
}

func visibleLen(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && s[j] != 'm' {
				j++
			}
			if j < len(s) {
				j++ // consume the final 'm'
			}
			i = j
			continue
		}
		n++
		i++
	}
	return n
}

func pad(s string, width int) string {
	if diff := width - visibleLen(s); diff > 0 {
		return s + strings.Repeat(" ", diff)
	}
	return s
}
