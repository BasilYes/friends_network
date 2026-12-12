// Package prompt implements the small line-oriented prompts shared by the
// provider and lighthouse interactive initialization flows.
package prompt

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// Prompter reads answers from In and writes questions to Out.
type Prompter struct {
	in     *bufio.Reader
	out    io.Writer
	inFile *os.File
}

// New returns a Prompter for the given streams.
func New(in io.Reader, out io.Writer) *Prompter {
	p := &Prompter{in: bufio.NewReader(in), out: out}
	if f, ok := in.(*os.File); ok {
		p.inFile = f
	}
	return p
}

// IsTerminal reports whether both streams are attached to a terminal.
func IsTerminal(in io.Reader, out io.Writer) bool {
	inFile, ok := in.(*os.File)
	if !ok || !term.IsTerminal(int(inFile.Fd())) {
		return false
	}
	outFile, ok := out.(*os.File)
	return ok && term.IsTerminal(int(outFile.Fd()))
}

// Line asks for a value, offering def when the operator presses enter.
func (p *Prompter) Line(label, def string, validate func(string) error) (string, error) {
	for {
		if def != "" {
			fmt.Fprintf(p.out, "%s [%s]: ", label, def)
		} else {
			fmt.Fprintf(p.out, "%s: ", label)
		}
		line, err := p.readLine()
		if err != nil {
			return "", err
		}
		value := strings.TrimSpace(line)
		if value == "" {
			value = def
		}
		if validate != nil {
			if err := validate(value); err != nil {
				fmt.Fprintf(p.out, "  %v\n", err)
				continue
			}
		}
		return value, nil
	}
}

// Int asks for a port-like integer between 1 and 65535.
func (p *Prompter) Int(label string, def int) (int, error) {
	value, err := p.Line(label, strconv.Itoa(def), func(s string) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return fmt.Errorf("enter a number")
		}
		if n < 1 || n > 65535 {
			return fmt.Errorf("must be between 1 and 65535")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(value)
}

// Confirm asks a yes/no question, defaulting to def on an empty answer.
func (p *Prompter) Confirm(label string, def bool) (bool, error) {
	suffix := " [y/N]: "
	if def {
		suffix = " [Y/n]: "
	}
	for {
		fmt.Fprint(p.out, label+suffix)
		line, err := p.readLine()
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			fmt.Fprintln(p.out, "  please answer y or n")
		}
	}
}

// Secret reads a value without echo when input is a terminal.
func (p *Prompter) Secret(label string) (string, error) {
	fmt.Fprintf(p.out, "%s: ", label)
	if p.inFile != nil && term.IsTerminal(int(p.inFile.Fd())) {
		b, err := term.ReadPassword(int(p.inFile.Fd()))
		fmt.Fprintln(p.out)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	line, err := p.readLine()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *Prompter) readLine() (string, error) {
	line, err := p.in.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", err
	}
	return line, nil
}
