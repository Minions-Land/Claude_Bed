// pwa/ansi.js
// Minimal ANSI/VT100 control sequence stripper. Handles CSI (ESC [ ...),
// OSC (ESC ] ... BEL/ST), and common single-char escapes.
const CSI_RE = /\x1b\[[0-?]*[ -\/]*[@-~]/g;
const OSC_RE = /\x1b\][^\x07\x1b]*(\x07|\x1b\\)/g;
const ESC_RE = /\x1b[@-Z\\-_]/g;

export function stripAnsi(s) {
  return s.replace(OSC_RE, '').replace(CSI_RE, '').replace(ESC_RE, '');
}

// Heuristic turn boundary detector for claude/codex TUI output.
// Markers (2026-05 versions):
//   "> "  user echo
//   "● " or "⏺ " claude/tool output marker
export function classifyLine(line) {
  if (line.startsWith('> ')) return { role: 'user', text: line.slice(2) };
  if (line.startsWith('● ') || line.startsWith('⏺ ')) return { role: 'tool', text: line.slice(2) };
  return { role: 'assistant', text: line };
}
