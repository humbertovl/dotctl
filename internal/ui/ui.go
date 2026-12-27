// Package ui is the presentation layer for plain terminal output. All
// rendering goes through Printer so it can be restyled (e.g. with lipgloss)
// without touching command logic.
package ui

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/humbertovl/dotctl/internal/paths"
)

// Symbol marks the kind of a row. A styled renderer can map each to a color.
type Symbol string

const (
	OK   Symbol = "✓"
	Info Symbol = "•"
	Warn Symbol = "!"
	Fail Symbol = "✗"
)

// Printer writes headings and aligned rows.
type Printer struct {
	out io.Writer
	tw  *tabwriter.Writer
}

// New returns a Printer writing to out.
func New(out io.Writer) *Printer {
	return &Printer{out: out, tw: tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)}
}

// Heading prints a section title.
func (p *Printer) Heading(title string) {
	p.Flush()
	fmt.Fprintln(p.out, title)
}

// Row prints one aligned row; columns line up until the next Flush/Heading.
func (p *Printer) Row(sym Symbol, cols ...string) {
	fmt.Fprintf(p.tw, "  %s %s\n", sym, strings.Join(cols, "\t"))
}

// Printf prints free text.
func (p *Printer) Printf(format string, a ...any) {
	p.Flush()
	fmt.Fprintf(p.out, format, a...)
}

// Flush writes pending rows.
func (p *Printer) Flush() { p.tw.Flush() }

// Path shortens a path for display.
func Path(s string) string { return paths.Contract(s) }

// Bytes formats a size in human units.
func Bytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
