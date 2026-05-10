package spotter

import (
	"regexp"
	"strings"
)

// Strip ANSI control sequences before pattern matching. We don't need
// perfect ANSI handling — just enough to find text payload.
var ansiRE = regexp.MustCompile(`\x1b\[[0-?]*[ -\/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// codeBlockDetector finds fenced markdown code blocks (```lang ... ```).
// A single block can span many feed() calls; state lives between calls.
type codeBlockDetector struct {
	buf    strings.Builder
	inside bool
	lang   string
	body   strings.Builder
}

func newCodeBlockDetector() *codeBlockDetector { return &codeBlockDetector{} }

func (d *codeBlockDetector) reset() {
	d.buf.Reset()
	d.inside = false
	d.lang = ""
	d.body.Reset()
}

func (d *codeBlockDetector) feed(chunk []byte) []Signal {
	stripped := ansiRE.ReplaceAllString(string(chunk), "")
	d.buf.WriteString(stripped)

	var out []Signal
	for {
		s := d.buf.String()
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			break
		}
		line := s[:idx]
		// Keep trailing content (after '\n') for the next iteration.
		d.buf.Reset()
		d.buf.WriteString(s[idx+1:])

		trimmed := strings.TrimRight(strings.TrimLeft(line, " \t"), " \t\r")
		if strings.HasPrefix(trimmed, "```") {
			if d.inside {
				out = append(out, Signal{
					Kind: "code_block",
					Meta: map[string]string{"lang": d.lang, "code": d.body.String()},
				})
				d.inside = false
				d.lang = ""
				d.body.Reset()
			} else {
				d.inside = true
				d.lang = strings.TrimPrefix(trimmed, "```")
				d.body.Reset()
			}
			continue
		}
		if d.inside {
			d.body.WriteString(line)
			d.body.WriteByte('\n')
		}
	}
	return out
}
