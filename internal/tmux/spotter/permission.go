package spotter

import (
	"regexp"
	"strings"
)

// Trigger phrases used by claude/codex permission prompts. Matching any of
// these on a line "arms" the detector, which then collects the next few
// option lines and emits a Signal.
var permissionTriggers = []*regexp.Regexp{
	regexp.MustCompile(`(?i)Do you want to (run|allow|proceed)`),
	regexp.MustCompile(`(?i)Allow (this|claude)`),
	regexp.MustCompile(`(?i)Proceed with`),
}

// Matches numbered menu items like:
//   "❯ 1. Yes"
//   "  2. No, and tell Claude what to do differently"
//   "│   3. Always allow"
var optionRE = regexp.MustCompile(`^[│\s❯>]*([0-9]+)\.\s*(.+?)\s*│?\s*$`)

type permissionDetector struct {
	buf        strings.Builder
	armed      bool
	promptLine string
	options    []string
	trailing   int // lines remaining to collect after trigger
}

func newPermissionDetector() *permissionDetector { return &permissionDetector{} }

func (d *permissionDetector) reset() {
	d.buf.Reset()
	d.armed = false
	d.promptLine = ""
	d.options = nil
	d.trailing = 0
}

func (d *permissionDetector) feed(chunk []byte) []Signal {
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
		d.buf.Reset()
		d.buf.WriteString(s[idx+1:])

		if !d.armed {
			for _, re := range permissionTriggers {
				if re.MatchString(line) {
					d.armed = true
					d.promptLine = strings.TrimSpace(trimBoxChars(line))
					d.trailing = 10
					d.options = nil
					break
				}
			}
			continue
		}

		if m := optionRE.FindStringSubmatch(line); m != nil {
			d.options = append(d.options, m[2])
		}
		d.trailing--
		// Emit if we've seen the bottom border, or we ran out of patience.
		if d.trailing <= 0 || strings.Contains(line, "╰") {
			if len(d.options) > 0 {
				out = append(out, Signal{
					Kind: "permission",
					Meta: map[string]string{
						"prompt":      d.promptLine,
						"options_csv": strings.Join(d.options, "|"),
					},
				})
			}
			d.armed = false
			d.promptLine = ""
			d.options = nil
			d.trailing = 0
		}
	}
	return out
}

func trimBoxChars(s string) string {
	return strings.Trim(s, " \t│╭╮╰╯─❯>")
}
