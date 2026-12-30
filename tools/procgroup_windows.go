//go:build windows

package tools

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func configureCmdProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		killWindowsProcessTreeFallback(cmd.Process.Pid)
		return cmd.Process.Kill()
	}
}

func killWindowsProcessTreeFallback(pid int) {
	if pid <= 0 {
		return
	}
	_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
}

// runManagedCmd starts cmd and assigns it to a Windows Job Object configured
// with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so timeouts and cancellations
// atomically terminate the entire child and grandchild process tree.
func runManagedCmd(ctx context.Context, cmd *exec.Cmd) error {
	configureCmdProcessGroup(cmd)

	job, jobErr := windows.CreateJobObject(nil, nil)
	if jobErr == nil {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		_, setErr := windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		)
		if setErr != nil {
			_ = windows.CloseHandle(job)
			job = 0
		}
	} else {
		job = 0
	}
	if job != 0 {
		defer func() { _ = windows.CloseHandle(job) }()
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	assigned := false
	if job != 0 && cmd.Process != nil {
		pHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
		if err == nil {
			if windows.AssignProcessToJobObject(job, pHandle) == nil {
				assigned = true
			}
			_ = windows.CloseHandle(pHandle)
		}
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if assigned && job != 0 {
				_ = windows.TerminateJobObject(job, 1)
			} else if cmd.Process != nil {
				killWindowsProcessTreeFallback(cmd.Process.Pid)
				_ = cmd.Process.Kill()
			}
		case <-done:
		}
	}()

	err := cmd.Wait()
	close(done)
	if assigned && job != 0 {
		_ = windows.TerminateJobObject(job, 0)
	}
	return err
}
