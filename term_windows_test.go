package rasterm

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These tests run Detect in a child process, in a pseudo console. The test
// plays the terminal. The console host that is part of Windows is between the
// two, and answers DA1 itself (D35).

// childEnv names the file that tells [TestDetectChild] what to do.
const childEnv = "RASTERM_TEST_CHILD"

// detectChild is what [TestDetectChild] reads and writes.
type detectChild struct {
	Env     map[string]string
	Timeout time.Duration

	Terminal      Terminal
	Pending, Left string
	Err           string
	Elapsed       time.Duration
	SameModes     bool
}

func TestDetectWindows(t *testing.T) {
	const (
		version = "\x1b[>0q"
		cell    = "\x1b[16t"
	)
	wezterm := map[string]string{"TERM_PROGRAM": "WezTerm"}
	tests := []struct {
		name    string
		env     map[string]string
		answers map[string]string
		timeout time.Duration
		exp     Terminal
		pending string
	}{
		{
			// the answers come after the answer of the host to DA1
			name:    "late answers",
			answers: map[string]string{version: "\x1bP>|foot(1.25.0)\x1b\\", cell: "\x1b[6;20;10t"},
			timeout: 5 * time.Second,
			exp:     Terminal{Source: SourceQuery, Name: "foot", Version: "1.25.0", Cell: image.Pt(10, 20)},
		},
		{
			name:    "protocol from the name",
			answers: map[string]string{version: "\x1bP>|WezTerm 20260101\x1b\\", cell: "\x1b[6;20;10t"},
			timeout: 5 * time.Second,
			exp: Terminal{
				Protocol: ITerm, Protocols: []Protocol{ITerm}, Source: SourceQuery,
				Name: "WezTerm", Version: "20260101", Cell: image.Pt(10, 20),
			},
		},
		{
			name:    "keys before the answers",
			answers: map[string]string{version: "aé😀", cell: "\x1b[6;20;10t"},
			timeout: 5 * time.Second,
			exp:     Terminal{Source: SourceQuery, Cell: image.Pt(10, 20)},
			pending: "aé😀",
		},
		{
			name:    "no answer",
			timeout: 300 * time.Millisecond,
			exp:     Terminal{Source: SourceQuery},
		},
		{
			name:    "no answer reads the environment",
			env:     wezterm,
			timeout: 300 * time.Millisecond,
			exp:     Terminal{Protocol: ITerm, Protocols: []Protocol{ITerm}, Source: SourceEnv},
		},
		{
			name:    "answers with no protocol read the environment",
			env:     wezterm,
			answers: map[string]string{cell: "\x1b[6;20;10t"},
			timeout: 5 * time.Second,
			exp:     Terminal{Protocol: ITerm, Protocols: []Protocol{ITerm}, Source: SourceEnv, Cell: image.Pt(10, 20)},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			res := runDetectChild(t, detectChild{Env: test.env, Timeout: test.timeout}, test.answers)
			if res.Err != "" {
				t.Fatalf("expected no error, got: %v", res.Err)
			}
			if !reflect.DeepEqual(res.Terminal, test.exp) {
				t.Errorf("expected %+v, got: %+v", test.exp, res.Terminal)
			}
			if res.Pending != test.pending {
				t.Errorf("expected the keys %q, got: %q", test.pending, res.Pending)
			}
			if res.Left != "" {
				t.Errorf("expected no input after Detect, got: %q", res.Left)
			}
			if !res.SameModes {
				t.Errorf("expected Detect to restore the modes of the console")
			}
			if limit := test.timeout + 2*time.Second; res.Elapsed > limit {
				t.Errorf("expected Detect to take at most %v, got: %v", limit, res.Elapsed)
			}
		})
	}
}

// TestDetectChild runs Detect for [TestDetectWindows], in the child process.
func TestDetectChild(t *testing.T) {
	path := os.Getenv(childEnv)
	if path == "" {
		t.Skip("only TestDetectWindows runs this")
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	var c detectChild
	if err := json.Unmarshal(buf, &c); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	in, out := windows.Handle(os.Stdin.Fd()), windows.Handle(os.Stdout.Fd())
	var before, after [2]uint32
	windows.GetConsoleMode(in, &before[0])
	windows.GetConsoleMode(out, &before[1])
	start := time.Now()
	term, pending, err := Detect(context.Background(), WithTimeout(c.Timeout),
		WithGetenv(func(k string) string { return c.Env[k] }))
	c.Elapsed, c.Terminal, c.Pending = time.Since(start), term, string(pending)
	if err != nil {
		c.Err = err.Error()
	}
	windows.GetConsoleMode(in, &after[0])
	windows.GetConsoleMode(out, &after[1])
	c.SameModes = before == after
	// an answer that Detect did not read comes to the program as input
	var k keyReader
	for deadline := time.Now().Add(200 * time.Millisecond); waitInput(context.Background(), in, deadline) == nil; {
		b, err := k.read(in)
		if err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
		c.Left += string(b)
	}
	if buf, err = json.Marshal(c); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

// runDetectChild runs [TestDetectChild] with c in a pseudo console, answers
// each query that is a key of answers, and returns what the child wrote.
func runDetectChild(t *testing.T, c detectChild, answers map[string]string) detectChild {
	t.Helper()
	path := filepath.Join(t.TempDir(), "child.json")
	buf, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	t.Setenv(childEnv, path)

	console, master := openPseudoConsole(t)
	go answerQueries(master, answers)
	process := startInConsole(t, console, []string{os.Args[0], "-test.run=^TestDetectChild$"})
	defer windows.CloseHandle(process)
	if event, err := windows.WaitForSingleObject(process, 20000); err != nil || event != windows.WAIT_OBJECT_0 {
		windows.TerminateProcess(process, 1)
		t.Fatalf("expected the child to end, got: %v %v", event, err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process, &code); err != nil || code != 0 {
		t.Fatalf("expected the child to pass, got: exit code %d, %v", code, err)
	}
	if buf, err = os.ReadFile(path); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	var res detectChild
	if err := json.Unmarshal(buf, &res); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	return res
}

// terminalSide is the side of the terminal of a pseudo console.
type terminalSide struct{ in, out *os.File }

// openPseudoConsole opens a pseudo console, and returns it and the side of the
// terminal.
func openPseudoConsole(t *testing.T) (windows.Handle, terminalSide) {
	t.Helper()
	inRead, in, err := os.Pipe()
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	out, outWrite, err := os.Pipe()
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	var console windows.Handle
	err = windows.CreatePseudoConsole(windows.Coord{X: 100, Y: 30}, windows.Handle(inRead.Fd()), windows.Handle(outWrite.Fd()), 0, &console)
	// the pseudo console has its own copies
	inRead.Close()
	outWrite.Close()
	if err != nil {
		t.Skipf("no pseudo console: %v", err)
	}
	t.Cleanup(func() {
		// this returns when answerQueries read all the output
		windows.ClosePseudoConsole(console)
		in.Close()
		out.Close()
	})
	return console, terminalSide{in: in, out: out}
}

// startInConsole starts args in console, and returns the process.
func startInConsole(t *testing.T, console windows.Handle, args []string) windows.Handle {
	t.Helper()
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	defer attrs.Delete()
	// the value of this attribute is the handle, not a pointer to it
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	cmd, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	// with no standard handles here, the child takes those of the console
	info := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	info.Cb = uint32(unsafe.Sizeof(info))
	info.Flags = windows.STARTF_USESTDHANDLES
	var p windows.ProcessInformation
	if err := windows.CreateProcess(nil, cmd, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &info.StartupInfo, &p); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	windows.CloseHandle(p.Thread)
	return p.Process
}

// answerQueries reads the output of a pseudo console until it closes, and
// writes the answer to each query that is a key of answers, once.
func answerQueries(master terminalSide, answers map[string]string) {
	var got []byte
	sent := make(map[string]bool)
	buf := make([]byte, 4096)
	for {
		n, err := master.out.Read(buf)
		if err != nil {
			return
		}
		got = append(got, buf[:n]...)
		// in the order of termQueries, as a terminal answers
		for _, q := range []string{"\x1b[>0q", "\x1b[16t"} {
			if a := answers[q]; a != "" && !sent[q] && bytes.Contains(got, []byte(q)) {
				sent[q] = true
				master.in.WriteString(a)
			}
		}
	}
}
