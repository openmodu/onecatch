//go:build !unix

package mobile

import "os"

func mapMobileFontFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
