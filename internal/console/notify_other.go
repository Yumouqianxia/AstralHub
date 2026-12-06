//go:build !windows

package console

import "errors"

func sendSystemNotification(title, message string, isError bool) error {
	return errors.New("系统桌面通知仅支持 Windows 平台")
}
