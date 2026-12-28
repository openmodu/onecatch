//go:build !darwin || ios

package keeldesktop

func installDockReopen(func()) bool { return true }
