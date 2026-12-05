package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Opening without sharing keeps one Hub in charge of this data directory.
func holdDataDirectory(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}

var tcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// engineListenerPID checks ownership before asking a process on 18767 to exit.
func engineListenerPID() (int, error) {
	const ownerPIDListener = 3
	size := uint32(0)
	result, _, _ := tcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, ownerPIDListener, 0)
	if result == 0 {
		return 0, nil
	}
	if result != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
		return 0, syscall.Errno(result)
	}
	for attempt := 0; attempt < 3; attempt++ {
		buf := make([]byte, size)
		result, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, ownerPIDListener, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if result != 0 {
			return 0, syscall.Errno(result)
		}
		const rowSize = 24 // MIB_TCPROW_OWNER_PID: six DWORDs
		count := int(binary.LittleEndian.Uint32(buf[:4]))
		for offset, row := 4, 0; row < count && offset+rowSize <= len(buf); offset, row = offset+rowSize, row+1 {
			entry := buf[offset : offset+rowSize]
			ip := binary.LittleEndian.Uint32(entry[4:8])
			if (ip == 0x0100007f || ip == 0) && binary.BigEndian.Uint16(entry[8:10]) == enginePort {
				return int(binary.LittleEndian.Uint32(entry[20:24])), nil
			}
		}
		return 0, nil
	}
	return 0, errors.New("无法读取端口的进程信息")
}

func createEngineJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func startOwned(cmd *exec.Cmd) (windows.Handle, error) {
	job, err := createEngineJob()
	if err != nil {
		return 0, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, proc)
		windows.CloseHandle(proc)
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		windows.CloseHandle(job)
		return 0, fmt.Errorf("跟踪 Yotta 进程：%w", err)
	}
	return job, nil
}

// isProcessNameRunning checks whether any process matching exeName (case-insensitive) is active.
func isProcessNameRunning(exeName string) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return false
	}
	for {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), exeName) {
			return true
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			return false
		}
	}
}
