package node

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var supportsPTY = sync.OnceValue(func() bool {
	return windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find() == nil
})

type conPTYProc struct {
	stdin, output *os.File
	process       windows.Handle
	mu            sync.Mutex
	console       windows.Handle
	job           windows.Handle
}

func startConPTY(cmd *exec.Cmd, cols, rows int) (_ *conPTYProc, err error) {
	size, err := consoleSize(cols, rows)
	if err != nil {
		return nil, err
	}
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	path := cmd.Path
	if !filepath.IsAbs(path) {
		path, err = exec.LookPath(filepath.Join(cmd.Dir, path))
		if err != nil {
			return nil, err
		}
	}
	app, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return nil, err
	}
	dir, err := windows.UTF16PtrFromString(cmd.Dir)
	if err != nil {
		return nil, err
	}
	var env []uint16
	for _, entry := range cmd.Environ() {
		value, err := windows.UTF16FromString(entry)
		if err != nil {
			return nil, err
		}
		env = append(env, value...)
	}
	env = append(env, 0)

	inputReader, inputWriter, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer inputReader.Close()
	defer func() {
		if err != nil {
			inputWriter.Close()
		}
	}()
	outputReader, outputWriter, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer outputWriter.Close()
	defer func() {
		if err != nil {
			outputReader.Close()
		}
	}()

	// The process attribute takes the HPCON value directly.
	var console unsafe.Pointer
	err = windows.CreatePseudoConsole(size, windows.Handle(inputReader.Fd()), windows.Handle(outputWriter.Fd()), 0, (*windows.Handle)(unsafe.Pointer(&console)))
	if err != nil {
		return nil, fmt.Errorf("create Windows pseudoconsole: %w", err)
	}
	defer func() {
		if err != nil {
			// Close the reader first because there is no output pump on this path.
			outputReader.Close()
			windows.ClosePseudoConsole(windows.Handle(uintptr(console)))
		}
	}()
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attributes.Delete()
	if err = attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, console, unsafe.Sizeof(console)); err != nil {
		return nil, err
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	// With null standard handles, the child opens its own console handles.
	// Without this flag Windows can copy the node's redirected stdio handles.
	startup.Flags = windows.STARTF_USESTDHANDLES

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			windows.CloseHandle(job)
		}
	}()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	var pinned runtime.Pinner
	pinned.Pin(&limits)
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	pinned.Unpin()
	if err != nil {
		return nil, err
	}

	var process windows.ProcessInformation
	const flags = windows.CREATE_SUSPENDED | windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	if err = windows.CreateProcess(app, command, nil, nil, false, flags, &env[0], dir, &startup.StartupInfo, &process); err != nil {
		return nil, fmt.Errorf("start Windows terminal process: %w", err)
	}
	defer windows.CloseHandle(process.Thread)
	defer func() {
		if err != nil {
			windows.TerminateProcess(process.Process, 1)
			windows.CloseHandle(process.Process)
		}
	}()
	if err = windows.AssignProcessToJobObject(job, process.Process); err != nil {
		return nil, err
	}
	if _, err = windows.ResumeThread(process.Thread); err != nil {
		return nil, err
	}
	return &conPTYProc{
		stdin: inputWriter, output: outputReader, process: process.Process,
		console: windows.Handle(uintptr(console)), job: job,
	}, nil
}

func consoleSize(cols, rows int) (windows.Coord, error) {
	const maxSize = 1024 // Bound the size of the console's screen buffer.
	if cols < 1 || cols > maxSize || rows < 1 || rows > maxSize {
		return windows.Coord{}, fmt.Errorf("invalid Windows terminal dimensions %d x %d", cols, rows)
	}
	return windows.Coord{X: int16(cols), Y: int16(rows)}, nil
}

func (p *conPTYProc) Stdin() io.WriteCloser { return p.stdin }
func (p *conPTYProc) Output() io.Reader     { return p.output }

func (p *conPTYProc) Resize(cols, rows int) error {
	size, err := consoleSize(cols, rows)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.console == 0 {
		return os.ErrClosed
	}
	return windows.ResizePseudoConsole(p.console, size)
}

func (p *conPTYProc) Kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job != 0 {
		windows.TerminateJobObject(p.job, 1)
		windows.CloseHandle(p.job)
		p.job = 0
	}
}

func (p *conPTYProc) Wait() (int, error) {
	defer windows.CloseHandle(p.process)
	_, err := windows.WaitForSingleObject(p.process, windows.INFINITE)
	p.Kill()
	p.mu.Lock()
	console := p.console
	p.console = 0
	p.mu.Unlock()
	// serveExec keeps reading output while Windows drains and closes ConPTY.
	windows.ClosePseudoConsole(console)
	p.stdin.Close()
	if err != nil {
		return -1, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.process, &code); err != nil {
		return -1, err
	}
	return int(code), nil
}
