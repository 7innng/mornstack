//go:build windows

// Package credentials stores custom-provider keys under their exact endpoint
// using the native Windows Credential Manager (per-user DPAPI encrypted).
package credentials

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/7innng/mornstack/internal/model"
)

const (
	servicePrefix           = "Mornstack API:"
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	maxCredentialBlobBytes  = 2560
)

var (
	advapi32    = windows.NewLazySystemDLL("advapi32.dll")
	procReadW   = advapi32.NewProc("CredReadW")
	procWriteW  = advapi32.NewProc("CredWriteW")
	procDeleteW = advapi32.NewProc("CredDeleteW")
	procFree    = advapi32.NewProc("CredFree")
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func targetName(endpoint string) string {
	return servicePrefix + endpoint
}

func Load(endpoint string) (string, error) {
	target, err := windows.UTF16PtrFromString(targetName(endpoint))
	if err != nil {
		return "", model.NewError(model.InvalidInput, "无法读取本机凭据中的 API Key，请重新填写。")
	}
	var cred *winCredential
	r1, _, _ := procReadW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	runtime.KeepAlive(target)
	if r1 == 0 || cred == nil {
		return "", model.NewError(model.InvalidInput, "无法读取 Windows 凭据管理器中的 API Key，请重新填写。")
	}
	defer procFree.Call(uintptr(unsafe.Pointer(cred)))

	if cred.CredentialBlob == nil || cred.CredentialBlobSize == 0 {
		return "", model.NewError(model.InvalidInput, "无法读取 Windows 凭据管理器中的 API Key，请重新填写。")
	}
	buf := unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)
	return string(buf), nil
}

func Save(endpoint, key string) error {
	blob := []byte(key)
	if len(blob) == 0 || len(blob) > maxCredentialBlobBytes {
		return model.NewError(model.InvalidInput, "API Key 长度无效或超出 Windows 凭据限制。")
	}
	target, err := windows.UTF16PtrFromString(targetName(endpoint))
	if err != nil {
		return model.NewError(model.InvalidInput, "无法保存 API Key 到 Windows 凭据管理器。")
	}
	user, err := windows.UTF16PtrFromString(endpoint)
	if err != nil {
		return model.NewError(model.InvalidInput, "无法保存 API Key 到 Windows 凭据管理器。")
	}
	comment, _ := windows.UTF16PtrFromString("Mornstack Custom API Key")
	cred := winCredential{
		Type:               credTypeGeneric,
		TargetName:         target,
		Comment:            comment,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
		UserName:           user,
	}
	r1, _, _ := procWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
	runtime.KeepAlive(cred)
	runtime.KeepAlive(target)
	runtime.KeepAlive(user)
	runtime.KeepAlive(comment)
	runtime.KeepAlive(blob)
	if r1 == 0 {
		return model.NewError(model.InvalidInput, "无法保存 API Key 到 Windows 凭据管理器。")
	}
	return nil
}

func Remove(endpoint string) error {
	target, err := windows.UTF16PtrFromString(targetName(endpoint))
	if err != nil {
		return model.NewError(model.InvalidInput, "无法从 Windows 凭据管理器移除 API Key。")
	}
	r1, _, callErr := procDeleteW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
	)
	runtime.KeepAlive(target)
	if r1 == 0 && !errors.Is(callErr, windows.ERROR_NOT_FOUND) {
		return model.NewError(model.InvalidInput, "无法从 Windows 凭据管理器移除 API Key。")
	}
	return nil
}
