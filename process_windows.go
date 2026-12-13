package main

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A suspended shell cannot spawn a child before it joins our private job.
// One-shot launchers deliberately leave their independent children alone.
type process struct {
	handle, job windows.Handle
	pid         uint32
}

func launch(line, dir, mode, path string) (*process, error) {
	shell, raw, err := commandLine(line, mode)
	if err != nil {
		return nil, err
	}
	exe, err := windows.UTF16PtrFromString(shell)
	if err != nil {
		return nil, err
	}
	cmd, err := windows.UTF16PtrFromString(raw)
	if err != nil {
		return nil, err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si.StartupInfo))
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_NEW_CONSOLE)
	redirect := mode != "terminal"
	if redirect {
		out, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		defer out.Close()
		in, err := os.Open(os.DevNull)
		if err != nil {
			return nil, err
		}
		defer in.Close()
		handles := []windows.Handle{windows.Handle(in.Fd()), windows.Handle(out.Fd())}
		for _, h := range handles {
			if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
				return nil, err
			}
		}
		attrs, err := windows.NewProcThreadAttributeList(1)
		if err != nil {
			return nil, err
		}
		defer attrs.Delete()
		if err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), 2*unsafe.Sizeof(handles[0])); err != nil {
			return nil, err
		}
		defer runtime.KeepAlive(handles)
		si.ProcThreadAttributeList = attrs.List()
		si.Cb = uint32(unsafe.Sizeof(si))
		si.Flags = windows.STARTF_USESTDHANDLES
		si.StdInput, si.StdOutput, si.StdErr = handles[0], handles[1], handles[1]
		flags = windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED | windows.EXTENDED_STARTUPINFO_PRESENT
	}
	var info windows.ProcessInformation
	if err = windows.CreateProcess(exe, cmd, nil, nil, redirect, flags, nil, cwd, &si.StartupInfo, &info); err != nil {
		return nil, err
	}
	defer windows.CloseHandle(info.Thread)
	p := &process{handle: info.Process, pid: info.ProcessId}
	if mode != "once" && mode != "native" {
		p.job, err = windows.CreateJobObject(nil, nil)
		var limit windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if err == nil {
			_, err = windows.SetInformationJobObject(p.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit)))
		}
		if err == nil {
			err = windows.AssignProcessToJobObject(p.job, p.handle)
		}
	}
	if err == nil {
		_, err = windows.ResumeThread(info.Thread)
	}
	if err != nil {
		windows.TerminateProcess(p.handle, 1)
		p.close()
		return nil, err
	}
	return p, nil
}
func (p *process) stop() error {
	if p.job != 0 {
		return windows.TerminateJobObject(p.job, 1)
	}
	return windows.TerminateProcess(p.handle, 1)
}
func (p *process) close() {
	if p.job != 0 {
		windows.CloseHandle(p.job)
	}
	windows.CloseHandle(p.handle)
}
func (p *process) wait() error {
	if _, err := windows.WaitForSingleObject(p.handle, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.handle, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("退出码 %d", code)
	}
	return nil
}
