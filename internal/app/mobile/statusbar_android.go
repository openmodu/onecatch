//go:build android

package mobile

import (
	"image/color"
	"reflect"
	"unsafe"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/window"
)

// syncSystemBars sets Android status and navigation bar colors through Gio's
// native StatusColor/NavigationColor options so GioView automatically switches
// WindowInsetsController light/dark bar icons based on background luminance.
func syncSystemBars(w *window.Window, bg color.NRGBA) {
	if w == nil {
		return
	}
	v := reflect.ValueOf(w)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return
	}
	field := v.Elem().FieldByName("win")
	if !field.IsValid() || field.IsNil() || field.Type() != reflect.TypeOf((*gioapp.Window)(nil)) {
		return
	}
	gioWin := *(*(*gioapp.Window))(unsafe.Pointer(field.UnsafeAddr()))
	if gioWin == nil {
		return
	}
	bg.A = 255
	gioWin.Option(gioapp.StatusColor(bg), gioapp.NavigationColor(bg))
}
