package spotter

import (
	"strings"
	"testing"
)

func TestCodeBlockBasic(t *testing.T) {
	s := New()
	text := "Here is a snippet:\n```python\ndef hi():\n    return 1\n```\nDone.\n"
	var sigs []Signal
	for _, chunk := range strings.SplitAfter(text, "\n") {
		sigs = append(sigs, s.Feed([]byte(chunk))...)
	}
	var blocks []Signal
	for _, sg := range sigs {
		if sg.Kind == "code_block" {
			blocks = append(blocks, sg)
		}
	}
	if len(blocks) != 1 {
		t.Fatalf("expected 1 code_block, got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Meta["lang"] != "python" {
		t.Errorf("lang = %q", blocks[0].Meta["lang"])
	}
	if !strings.Contains(blocks[0].Meta["code"], "def hi()") {
		t.Errorf("code missing: %q", blocks[0].Meta["code"])
	}
}

func TestCodeBlockNoLang(t *testing.T) {
	s := New()
	sigs := s.Feed([]byte("```\nraw\ntext\n```\n"))
	if len(sigs) != 1 || sigs[0].Meta["lang"] != "" {
		t.Errorf("expected empty lang, got %+v", sigs)
	}
}

func TestNoCodeBlock(t *testing.T) {
	s := New()
	sigs := s.Feed([]byte("just some text\nno fences here\n"))
	for _, sg := range sigs {
		if sg.Kind == "code_block" {
			t.Errorf("false positive: %+v", sg)
		}
	}
}

func TestPermissionPrompt(t *testing.T) {
	s := New()
	sample := "" +
		"╭─ Bash ─╮\n" +
		"│ pytest │\n" +
		"│        │\n" +
		"│ Do you want to run this?\n" +
		"│ ❯ 1. Yes\n" +
		"│   2. No, and tell Claude what to do differently\n" +
		"╰────────╯\n"
	sigs := s.Feed([]byte(sample))

	var perms []Signal
	for _, sg := range sigs {
		if sg.Kind == "permission" {
			perms = append(perms, sg)
		}
	}
	if len(perms) != 1 {
		t.Fatalf("expected 1 permission, got %d: %+v", len(perms), perms)
	}
	if perms[0].Meta["prompt"] == "" {
		t.Error("empty prompt")
	}
	if perms[0].Meta["options_csv"] == "" {
		t.Error("empty options")
	}
}

func TestPermissionAcrossChunks(t *testing.T) {
	s := New()
	full := "╭─ Bash ─╮\n│ Do you want to allow this?\n│ ❯ 1. Yes\n│   2. No\n╰╯\n"
	// Split into 7-byte chunks to stress the cross-chunk buffer.
	var sigs []Signal
	for i := 0; i < len(full); i += 7 {
		end := i + 7
		if end > len(full) {
			end = len(full)
		}
		sigs = append(sigs, s.Feed([]byte(full[i:end]))...)
	}
	found := 0
	for _, sg := range sigs {
		if sg.Kind == "permission" {
			found++
		}
	}
	if found != 1 {
		t.Errorf("expected 1 permission across chunks, got %d", found)
	}
}
