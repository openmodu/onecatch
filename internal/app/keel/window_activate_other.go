//go:build !linux || android

package keeldesktop

func (a *app) raiseMainWindow(token string) {
	if a.window == nil || a.window.Closed() {
		return
	}
	if token != "" {
		a.window.Activate(token)
		return
	}
	a.window.Raise()
}
