//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	procStartServiceCtrlDispatcherW    = advapi32.NewProc("StartServiceCtrlDispatcherW")
	procRegisterServiceCtrlHandlerExW  = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	procSetServiceStatus               = advapi32.NewProc("SetServiceStatus")
)

const (
	serviceWin32OwnProcess = 0x00000010
	serviceStopped         = 0x00000001
	serviceStartPending    = 0x00000002
	serviceStopPending     = 0x00000003
	serviceRunning         = 0x00000004
	serviceAcceptStop      = 0x00000001
	serviceAcceptShutdown  = 0x00000004
	serviceControlStop     = 0x00000001
	serviceControlShutdown = 0x00000005
)

type serviceTableEntryW struct {
	ServiceName *uint16
	ServiceProc uintptr
}

type serviceStatus struct {
	ServiceType             uint32
	CurrentState            uint32
	ControlsAccepted        uint32
	Win32ExitCode           uint32
	ServiceSpecificExitCode uint32
	CheckPoint              uint32
	WaitHint                uint32
}

func runAsWindowsService(startFn func() error, stopFn func()) (bool, error) {
	svcName, _ := syscall.UTF16PtrFromString("DropTche")
	stopCh := make(chan struct{}, 1)

	var statusHandle uintptr
	reportStatus := func(state, controls, waitHint uint32) {
		st := serviceStatus{
			ServiceType:      serviceWin32OwnProcess,
			CurrentState:     state,
			ControlsAccepted: controls,
			WaitHint:         waitHint,
		}
		procSetServiceStatus.Call(statusHandle, uintptr(unsafe.Pointer(&st)))
	}

	ctrlHandler := syscall.NewCallback(func(ctrl, eventType, eventData, ctx uintptr) uintptr {
		switch uint32(ctrl) {
		case serviceControlStop, serviceControlShutdown:
			reportStatus(serviceStopPending, 0, 5000)
			select {
			case stopCh <- struct{}{}:
			default:
			}
		}
		return 0
	})

	svcMain := syscall.NewCallback(func(argc uint32, argv **uint16) uintptr {
		statusHandle, _, _ = procRegisterServiceCtrlHandlerExW.Call(
			uintptr(unsafe.Pointer(svcName)),
			ctrlHandler,
			0,
		)
		if statusHandle == 0 {
			return 0
		}
		reportStatus(serviceStartPending, 0, 3000)

		errCh := make(chan error, 1)
		go func() {
			errCh <- startFn()
		}()

		reportStatus(serviceRunning, serviceAcceptStop|serviceAcceptShutdown, 0)

		select {
		case <-stopCh:
			if stopFn != nil {
				stopFn()
			}
		case <-errCh:
		}
		reportStatus(serviceStopped, 0, 0)
		return 0
	})

	table := [2]serviceTableEntryW{
		{ServiceName: svcName, ServiceProc: svcMain},
		{ServiceName: nil, ServiceProc: 0},
	}

	ret, _, err := procStartServiceCtrlDispatcherW.Call(uintptr(unsafe.Pointer(&table[0])))
	if ret == 0 {
		return false, err
	}
	return true, nil
}
