//go:build windows

package zhexrt

import "testing"

// TestTranslateConsoleKeyPinnedSet pins the Windows console-event mapping to
// the same pinned key strings the Unix decoder produces. Windows CI has no
// host in this suite; this pure mapping test compiles under GOOS=windows.
func TestTranslateConsoleKeyPinnedSet(t *testing.T) {
	for _, tc := range []struct {
		name  string
		vk    uint16
		ch    uint16
		state uint32
		want  string
	}{
		{"up", vkUp, 0, 0, "\x1b[A"},
		{"down", vkDown, 0, 0, "\x1b[B"},
		{"right", vkRight, 0, 0, "\x1b[C"},
		{"left", vkLeft, 0, 0, "\x1b[D"},
		{"home", vkHome, 0, 0, "\x1b[H"},
		{"end", vkEnd, 0, 0, "\x1b[F"},
		{"delete", vkDelete, 0, 0, "\x1b[3~"},
		{"page up", vkPrior, 0, 0, "\x1b[5~"},
		{"page down", vkNext, 0, 0, "\x1b[6~"},
		{"tab", vkTab, '\t', 0, "\t"},
		{"shift-tab", vkTab, '\t', shiftPressed, "\x1b[Z"},
		{"backspace", vkBack, 0x08, 0, "\x7f"},
		{"enter", vkReturn, '\r', 0, "\r"},
		{"escape", vkEscape, 0x1b, 0, "\x1b"},
		{"ctrl-c", 0x43, 0x03, 0, "\x03"},
		{"letter", 0x41, 'a', 0, "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := translateConsoleKey(tc.vk, tc.ch, tc.state)
			if !ok || got != tc.want {
				t.Fatalf("translateConsoleKey = %q ok %v, want %q", got, ok, tc.want)
			}
		})
	}
	if _, ok := translateConsoleKey(0x70, 0, 0); ok {
		t.Fatal("a function key with no character must be skipped")
	}
}
