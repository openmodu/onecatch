//go:build ios

package mobile

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework UIKit -framework PhotosUI -framework UniformTypeIdentifiers

extern void onecatchIOSPickImages(long long callbackID, int maxCount);
*/
import "C"

import (
	"net/http"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/service/worker"
)

type iosPickSession struct {
	images []pickedImage
	done   func([]pickedImage, string)
}

var (
	iosPickSeq      atomic.Int64
	iosPickMu       sync.Mutex
	iosPickSessions = map[int64]*iosPickSession{}
)

func platformClipboardReader(_ *window.Window) core.ClipboardReader {
	return nil
}

func pickPlatformImages(_ *window.Window, maxCount int, done func([]pickedImage, string)) {
	if maxCount <= 0 {
		done(nil, "")
		return
	}
	id := iosPickSeq.Add(1)
	iosPickMu.Lock()
	iosPickSessions[id] = &iosPickSession{done: done}
	iosPickMu.Unlock()

	C.onecatchIOSPickImages(C.longlong(id), C.int(maxCount))
}

//export onecatchIOSOnImagePicked
func onecatchIOSOnImagePicked(callbackID C.longlong, cName *C.char, cMime *C.char, data unsafe.Pointer, length C.int) {
	if data == nil || length <= 0 || int(length) > worker.MaxSharedImageBytes {
		return
	}
	raw := C.GoBytes(data, length)
	name := "photo.jpg"
	if cName != nil {
		if s := C.GoString(cName); s != "" {
			name = s
		}
	}
	mime := ""
	if cMime != nil {
		mime = C.GoString(cMime)
	}
	if mime == "" {
		mime = http.DetectContentType(raw)
	}
	if !worker.IsPreviewImage(mime) {
		return
	}
	iosPickMu.Lock()
	if sess := iosPickSessions[int64(callbackID)]; sess != nil {
		sess.images = append(sess.images, pickedImage{
			Name:     name,
			MIMEType: mime,
			Data:     raw,
		})
	}
	iosPickMu.Unlock()
}

//export onecatchIOSOnPickDone
func onecatchIOSOnPickDone(callbackID C.longlong, cErr *C.char) {
	errMsg := ""
	if cErr != nil {
		errMsg = C.GoString(cErr)
	}
	iosPickMu.Lock()
	sess := iosPickSessions[int64(callbackID)]
	delete(iosPickSessions, int64(callbackID))
	iosPickMu.Unlock()
	if sess != nil && sess.done != nil {
		images := sess.images
		go sess.done(images, errMsg)
	}
}
