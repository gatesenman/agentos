package node

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestConPTY(t *testing.T) {
	if !supportsPTY() {
		t.Skip("Windows pseudoconsole unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestConPTYHelper$")
	cmd.Dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(cmd.Dir, "working-directory-marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(cmd.Environ(), "AGENTOS_PTY_MARKER=pty:")
	p, err := startExec(cmd, true, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	output := make(chan []byte, 1)
	ready := make(chan struct{})
	go func() {
		reader := p.Output()
		defer reader.(io.Closer).Close()
		var data bytes.Buffer
		buf := make([]byte, 4096)
		announced := false
		for {
			n, err := reader.Read(buf)
			data.Write(buf[:n])
			if !announced && bytes.Contains(data.Bytes(), []byte("terminal ready")) {
				close(ready)
				announced = true
			}
			if err != nil {
				output <- data.Bytes()
				return
			}
		}
	}()
	timer := time.AfterFunc(10*time.Second, p.Kill)
	defer timer.Stop()
	select {
	case <-ready:
		if err := p.Resize(97, 31); err != nil {
			t.Error(err)
		}
		if _, err := io.WriteString(p.Stdin(), "输入\r"); err != nil {
			t.Error(err)
		}
	case data := <-output:
		p.Wait()
		t.Fatalf("terminal exited before becoming ready: %q", data)
	}
	code, err := p.Wait()
	if err != nil {
		t.Fatal(err)
	}
	data := <-output
	if code != 7 || !bytes.Contains(data, []byte("pty:输入:97")) {
		t.Fatalf("code=%d output=%q", code, data)
	}
}

func TestConPTYHelper(t *testing.T) {
	marker := os.Getenv("AGENTOS_PTY_MARKER")
	if marker == "" {
		return
	}
	if _, err := os.Stat("working-directory-marker"); err != nil {
		t.Fatal(err)
	}
	input, output := windows.Handle(os.Stdin.Fd()), windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(input, &mode); err != nil {
		t.Fatalf("stdin: %v", err)
	}
	fmt.Println("terminal ready")
	var info windows.ConsoleScreenBufferInfo
	for range 100 {
		if err := windows.GetConsoleScreenBufferInfo(output, &info); err != nil {
			t.Fatalf("stdout: %v", err)
		}
		if info.Size.X == 97 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	var units [64]uint16
	var count uint32
	if err := windows.ReadConsole(input, &units[0], uint32(len(units)), &count, nil); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("%s%s:%d\n", marker, strings.TrimSpace(windows.UTF16ToString(units[:count])), info.Size.X)
	os.Exit(7)
}
