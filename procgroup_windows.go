//go:build windows

package main

// Every command a project runs goes into its own Windows "job". A job ties a
// program and everything it starts together: when the command is stopped,
// times out, finishes, or the app closes, the whole group goes with it, so
// nothing keeps running in the background unnoticed.

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	ntdll                         = syscall.NewLazyDLL("ntdll.dll")
	procCreateJobObjectW          = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject   = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject  = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject        = kernel32.NewProc("TerminateJobObject")
	procQueryInformationJobObject = kernel32.NewProc("QueryInformationJobObject")
	procNtResumeProcess           = ntdll.NewProc("NtResumeProcess")
)

const (
	createSuspended         = 0x00000004
	jobKillOnClose          = 0x00002000
	jobExtendedLimitInfo    = 9
	jobBasicAccountingInfo  = 1
	processSetQuota         = 0x0100
	processTerminate        = 0x0001
	processSuspendResume    = 0x0800
	processQueryLimitedInfo = 0x1000
)

type jobBasicLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount, WriteOperationCount, OtherOperationCount uint64
	ReadTransferCount, WriteTransferCount, OtherTransferCount    uint64
}

type jobExtendedLimit struct {
	BasicLimitInformation jobBasicLimit
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type jobAccounting struct {
	TotalUserTime, TotalKernelTime, ThisPeriodTotalUserTime, ThisPeriodTotalKernelTime int64
	TotalPageFaultCount, TotalProcesses, ActiveProcesses, TotalTerminatedProcesses     uint32
}

type procGroup struct {
	job syscall.Handle
	pid int
}

// startGrouped starts c inside a new job. The process starts paused and is
// only let go once it's in the job, so nothing it starts can slip out.
// If jobs aren't available it still starts the command normally.
func startGrouped(c *exec.Cmd) (*procGroup, error) {
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job != 0 {
		var info jobExtendedLimit
		info.BasicLimitInformation.LimitFlags = jobKillOnClose
		r, _, _ := procSetInformationJobObject.Call(job, jobExtendedLimitInfo, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
		if r == 0 {
			syscall.CloseHandle(syscall.Handle(job))
			job = 0
		}
	}
	if job == 0 {
		if err := c.Start(); err != nil {
			return nil, err
		}
		return &procGroup{pid: c.Process.Pid}, nil
	}
	c.SysProcAttr.CreationFlags |= createSuspended
	if err := c.Start(); err != nil {
		syscall.CloseHandle(syscall.Handle(job))
		return nil, err
	}
	g := &procGroup{job: syscall.Handle(job), pid: c.Process.Pid}
	h, err := syscall.OpenProcess(processSetQuota|processTerminate|processSuspendResume|processQueryLimitedInfo, false, uint32(c.Process.Pid))
	if err != nil {
		// Can't put it in the job; let it run as a normal process.
		_ = resumeByPid(c.Process.Pid)
		syscall.CloseHandle(g.job)
		g.job = 0
		return g, nil
	}
	defer syscall.CloseHandle(h)
	if r, _, _ := procAssignProcessToJobObject.Call(uintptr(g.job), uintptr(h)); r == 0 {
		syscall.CloseHandle(g.job)
		g.job = 0
	}
	if r, _, _ := procNtResumeProcess.Call(uintptr(h)); r != 0 {
		_ = c.Process.Kill()
		g.Close()
		return nil, errors.New("couldn't start the command")
	}
	return g, nil
}

func resumeByPid(pid int) error {
	h, err := syscall.OpenProcess(processSuspendResume, false, uint32(pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	procNtResumeProcess.Call(uintptr(h))
	return nil
}

// Running reports how many programs in the group are still running.
func (g *procGroup) Running() int {
	if g == nil || g.job == 0 {
		return 0
	}
	var acc jobAccounting
	r, _, _ := procQueryInformationJobObject.Call(uintptr(g.job), jobBasicAccountingInfo, uintptr(unsafe.Pointer(&acc)), unsafe.Sizeof(acc), 0)
	if r == 0 {
		return 0
	}
	return int(acc.ActiveProcesses)
}

// Close stops everything still running in the group.
func (g *procGroup) Close() {
	if g == nil {
		return
	}
	if g.job == 0 {
		_ = killTree(g.pid)
		return
	}
	procTerminateJobObject.Call(uintptr(g.job), 1)
	syscall.CloseHandle(g.job)
	g.job = 0
}
