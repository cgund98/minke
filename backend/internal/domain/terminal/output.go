package terminal

import (
	"bytes"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"
)

// recentOutput is the end of what a shell has written.
type recentOutput struct {
	kept  []byte
	end   int64           // The position after the last byte.
	modes map[string]byte // How the part that is gone has left each: h for on, l for off.
}

// modeSwitch is how programs switch what a terminal does, such as the second screen that
// vim uses, or what the arrow keys send.
// It also finds the two commands that reset a terminal, as the program reset does.
var modeSwitch = regexp.MustCompile(`\x1b\[\?([0-9;]+)([hl])|\x1bc|\x1b\[!p`)

// modesKeptBySoftReset are the second screen, and what the mouse sends.
var modesKeptBySoftReset = []string{"9", "47", "1000", "1002", "1003", "1005", "1006", "1015", "1016", "1047", "1049"}

func (o *recentOutput) start() int64 { return o.end - int64(len(o.kept)) }

func (o *recentOutput) add(data []byte) {
	o.kept = append(o.kept, data...)
	o.end += int64(len(data))
	// Seldom, because each time moves all that is kept.
	if len(o.kept) <= 2*keptOutput {
		return
	}
	cut := cleanCut(o.kept, len(o.kept)-keptOutput)
	for _, found := range modeSwitch.FindAllSubmatch(o.kept[:cut], -1) {
		switch string(found[0]) {
		case "\x1bc":
			clear(o.modes)
			continue
		case "\x1b[!p":
			maps.DeleteFunc(o.modes, func(mode string, _ byte) bool { return !slices.Contains(modesKeptBySoftReset, mode) })
			continue
		}
		for mode := range bytes.SplitSeq(found[1], []byte(";")) {
			if o.modes == nil {
				o.modes = map[string]byte{}
			}
			o.modes[string(mode)] = found[2][0]
		}
	}
	o.kept = append(o.kept[:0], o.kept[cut:]...)
}

// cleanCut moves a cut to before the letter or the command that it would split.
func cleanCut(data []byte, cut int) int {
	const longestCommand = 64
	begin := max(0, cut-longestCommand)
	if escape := bytes.LastIndexByte(data[begin:cut], 0x1b); escape >= 0 {
		command := data[begin+escape : cut]
		// Most commands are ESC [, numbers, and a letter.
		if len(command) < 3 || command[1] == '[' && !bytes.ContainsFunc(command[2:], func(r rune) bool { return r >= '@' && r <= '~' }) {
			return begin + escape
		}
	}
	for back := range utf8.UTFMax {
		if cut-back >= 0 && cut-back < len(data) && utf8.RuneStart(data[cut-back]) {
			return cut - back
		}
	}
	return cut
}

// from returns up to limit bytes after a position. What is asked for has to be kept.
func (o *recentOutput) from(position, limit int64) []byte {
	begin := position - o.start()
	return bytes.Clone(o.kept[begin:min(begin+limit, int64(len(o.kept)))])
}

// switches returns what brings a new terminal into the state in which the kept part
// begins. It is empty when nothing is gone.
func (o *recentOutput) switches() []byte {
	var switches []byte
	modes := slices.SortedFunc(maps.Keys(o.modes), func(a, b string) int {
		x, _ := strconv.Atoi(a)
		y, _ := strconv.Atoi(b)
		return x - y
	})
	for _, mode := range modes {
		switches = fmt.Appendf(switches, "\x1b[?%s%c", mode, o.modes[mode])
	}
	return switches
}
