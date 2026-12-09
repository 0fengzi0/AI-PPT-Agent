//go:build !windows

package providers

import "fmt"

// Enable persisted keys only after the platform keychain adapter is verified.
func seal(b []byte) ([]byte, error) {
	return nil, fmt.Errorf("OS_KEYCHAIN_UNAVAILABLE: 此平台的系统钥匙串适配尚未验收")
}
func unseal(b []byte) ([]byte, error) { return nil, fmt.Errorf("OS_KEYCHAIN_UNAVAILABLE") }
