//go:build windows

package console

import (
	"errors"
	"syscall"
	"unsafe"
)

var (
	dpapiCrypt32           = syscall.NewLazyDLL("crypt32.dll")
	dpapiKernel32          = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData   = dpapiCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = dpapiCrypt32.NewProc("CryptUnprotectData")
	procDPAPILocalFree     = dpapiKernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func protectSecretBytes(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, nil
	}
	in := dataBlob{
		cbData: uint32(len(plain)),
		pbData: &plain[0],
	}
	var out dataBlob
	const cryptProtectUIForbidden = 0x1
	r1, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("CryptProtectData failed")
	}
	defer func() {
		raw := unsafe.Slice(out.pbData, out.cbData)
		clear(raw)
		procDPAPILocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	}()
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}

func unprotectSecretBytes(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	in := dataBlob{
		cbData: uint32(len(cipher)),
		pbData: &cipher[0],
	}
	var out dataBlob
	const cryptProtectUIForbidden = 0x1
	r1, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("CryptUnprotectData failed")
	}
	defer func() {
		raw := unsafe.Slice(out.pbData, out.cbData)
		clear(raw)
		procDPAPILocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	}()
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}
