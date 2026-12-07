//go:build !windows && !darwin && !linux && !android

package arkaw

func newPlatformInhibitor() Inhibitor {
	return noopInhibitor{}
}
