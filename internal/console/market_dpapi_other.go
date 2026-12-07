//go:build !windows

package console

import "errors"

var errSecretPersistenceUnsupported = errors.New("当前系统暂不支持加密持久化登录凭证，仅保留本次会话有效")

func protectSecretBytes(_ []byte) ([]byte, error) {
	return nil, errSecretPersistenceUnsupported
}

func unprotectSecretBytes(_ []byte) ([]byte, error) {
	return nil, errSecretPersistenceUnsupported
}
