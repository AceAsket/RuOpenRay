//go:build !linux

package system

func diskInfoPlatform(string) (map[string]any, bool) {
	return nil, false
}
