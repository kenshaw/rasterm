package rasterm

import (
	"context"
	"errors"
	"os"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

// canQueryTerm returns true when the terminal of in and out can answer a
// query. Both must be consoles. A dumb terminal and the terminals of Emacs do
// not answer, so the package does not ask them.
func canQueryTerm(in, out *os.File, getenv func(string) string) bool {
	switch {
	case in == nil, out == nil:
		return false
	case getenv("TERM") == "dumb", getenv("INSIDE_EMACS") != "":
		return false
	}
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(in.Fd()), &mode) == nil &&
		windows.GetConsoleMode(windows.Handle(out.Fd()), &mode) == nil
}

// termQuery writes the queries req to out, and returns the answers that the
// terminal writes to in, and the bytes that it read that are not part of an
// answer. in and out go back to their modes after.
//
// The package reads one input record at a time, and stops after the last
// answer, so that it never reads a key after the answers. It waits up to
// timeout. It returns [ErrTermResponseTimedOut] when the answer to DA1 does not
// come in time.
//
// A console host is between the program and the terminal. The host of Windows
// Terminal passes each query to the terminal. The host that is part of Windows
// answers DA1 itself, before the terminal can answer the other queries. So when
// the answer to DA1 is the first one, the package waits for the cell size, which
// is the last answer before DA1, up to timeout (D35).
func termQuery(ctx context.Context, in, out *os.File, req string, timeout time.Duration) (_ [][]byte, pending []byte, err error) {
	hin, hout := windows.Handle(in.Fd()), windows.Handle(out.Fd())
	var inMode, outMode uint32
	if windows.GetConsoleMode(hin, &inMode) != nil || windows.GetConsoleMode(hout, &outMode) != nil {
		return nil, nil, ErrNonTTY
	}
	// a console before Windows 10 does not take these modes, and answers nothing
	if windows.SetConsoleMode(hout, outMode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return nil, nil, ErrTermResponseTimedOut
	}
	defer func() {
		if e := windows.SetConsoleMode(hout, outMode); err == nil {
			err = e
		}
	}()
	if windows.SetConsoleMode(hin, windows.ENABLE_VIRTUAL_TERMINAL_INPUT) != nil {
		return nil, nil, ErrTermResponseTimedOut
	}
	defer func() {
		if e := windows.SetConsoleMode(hin, inMode); err == nil {
			err = e
		}
	}()
	if _, err := out.WriteString(req); err != nil {
		return nil, nil, err
	}
	deadline := time.Now().Add(timeout)
	var s replyScanner
	var k keyReader
	// hostFirst is true when the host answered DA1 before the terminal answered
	var hostFirst bool
	for !s.done || hostFirst && !hasCellSize(s.replies) {
		if err := waitInput(ctx, hin, deadline); err != nil {
			if hostFirst && errors.Is(err, ErrTermResponseTimedOut) {
				break
			}
			return s.replies, s.flush(), err
		}
		buf, err := k.read(hin)
		if err != nil {
			return s.replies, s.flush(), err
		}
		for _, b := range buf {
			s.add(b)
		}
		hostFirst = hostFirst || s.done && len(s.replies) == 1
	}
	return s.replies, s.flush(), nil
}

// waitInput waits until h has input, until deadline, or until ctx is done. It
// returns [ErrTermResponseTimedOut] when deadline passes with no input, and
// the error of ctx when ctx is done. It waits in slices of [waitSlice], so
// that a cancel stops the wait soon.
func waitInput(ctx context.Context, h windows.Handle, deadline time.Time) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		d := time.Until(deadline)
		if d <= 0 {
			return ErrTermResponseTimedOut
		}
		d = min(d, waitSlice)
		switch event, err := windows.WaitForSingleObject(h, uint32((d+time.Millisecond-1)/time.Millisecond)); {
		case err != nil:
			return err
		case event == windows.WAIT_OBJECT_0:
			return nil
		}
	}
}

// waitSlice is the longest that [waitInput] waits before it checks its context.
const waitSlice = 20 * time.Millisecond

// keyReader reads the characters of the keys of a console as UTF-8.
type keyReader struct {
	// high is the first half of a surrogate pair, or 0
	high rune
}

// read reads one input record of h, and returns the bytes of its character.
// It returns no bytes for a record that is not a key with a character, such as
// a change of the focus or of the size.
func (k *keyReader) read(h windows.Handle) ([]byte, error) {
	var rec inputRecord
	var n uint32
	if ok, _, err := procReadConsoleInput.Call(uintptr(h), uintptr(unsafe.Pointer(&rec)), 1, uintptr(unsafe.Pointer(&n))); ok == 0 {
		return nil, err
	}
	switch {
	case n == 0, rec.eventType != keyEvent, rec.char == 0:
		return nil, nil
	// a character that is not on the keyboard comes when Alt goes up
	case rec.keyDown == 0 && rec.keyCode != windows.VK_MENU:
		return nil, nil
	}
	c := rune(rec.char)
	switch {
	case utf16.IsSurrogate(c) && k.high == 0:
		k.high = c
		return nil, nil
	case k.high != 0:
		c, k.high = utf16.DecodeRune(k.high, c), 0
	}
	return utf8.AppendRune(nil, c), nil
}

// inputRecord is INPUT_RECORD of Windows, with KEY_EVENT_RECORD as its event.
type inputRecord struct {
	eventType uint16
	_         uint16
	keyDown   int32
	repeat    uint16
	keyCode   uint16
	scanCode  uint16
	char      uint16
	state     uint32
}

// keyEvent is KEY_EVENT, the type of an [inputRecord] that holds a key.
const keyEvent = 1

// procReadConsoleInput is ReadConsoleInputW, which x/sys does not have.
var procReadConsoleInput = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReadConsoleInputW")
