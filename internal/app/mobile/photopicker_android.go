//go:build android

package mobile

/*
#include <jni.h>
#include <stdlib.h>

static int onecatchPickImages(JavaVM *jvm, jobject view, jlong callbackId, jint maxCount) {
	if (jvm == NULL || view == NULL) {
		return -1;
	}
	JNIEnv *env = NULL;
	int didAttach = 0;
	jint res = (*jvm)->GetEnv(jvm, (void **)&env, JNI_VERSION_1_6);
	if (res == JNI_EDETACHED) {
		if ((*jvm)->AttachCurrentThread(jvm, &env, NULL) != JNI_OK) {
			return -2;
		}
		didAttach = 1;
	} else if (res != JNI_OK) {
		return -3;
	}

	int rc = 0;
	jclass viewCls = NULL;
	jclass clsCls = NULL;
	jclass loaderCls = NULL;
	jobject loader = NULL;
	jstring nameStr = NULL;
	jclass pickerCls = NULL;

	viewCls = (*env)->GetObjectClass(env, view);
	if (viewCls == NULL) { rc = -4; goto done; }

	clsCls = (*env)->FindClass(env, "java/lang/Class");
	if (clsCls == NULL) { rc = -5; goto done; }

	jmethodID getLoaderMid = (*env)->GetMethodID(env, clsCls, "getClassLoader", "()Ljava/lang/ClassLoader;");
	if (getLoaderMid == NULL) { rc = -6; goto done; }

	loader = (*env)->CallObjectMethod(env, viewCls, getLoaderMid);
	if (loader == NULL || (*env)->ExceptionCheck(env)) { rc = -7; goto done; }

	loaderCls = (*env)->FindClass(env, "java/lang/ClassLoader");
	if (loaderCls == NULL) { rc = -8; goto done; }

	jmethodID loadClassMid = (*env)->GetMethodID(env, loaderCls, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;");
	if (loadClassMid == NULL) { rc = -9; goto done; }

	nameStr = (*env)->NewStringUTF(env, "com.openmodu.onecatch.mobile.PhotoPickerFragment");
	if (nameStr == NULL) { rc = -10; goto done; }

	pickerCls = (jclass)(*env)->CallObjectMethod(env, loader, loadClassMid, nameStr);
	if (pickerCls == NULL || (*env)->ExceptionCheck(env)) { rc = -11; goto done; }

	jmethodID pickMid = (*env)->GetStaticMethodID(env, pickerCls, "pick", "(Landroid/view/View;JI)V");
	if (pickMid == NULL || (*env)->ExceptionCheck(env)) { rc = -12; goto done; }

	(*env)->CallStaticVoidMethod(env, pickerCls, pickMid, view, callbackId, maxCount);
	if ((*env)->ExceptionCheck(env)) { rc = -13; goto done; }

done:
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionClear(env);
	}
	if (pickerCls != NULL) (*env)->DeleteLocalRef(env, pickerCls);
	if (nameStr != NULL) (*env)->DeleteLocalRef(env, nameStr);
	if (loaderCls != NULL) (*env)->DeleteLocalRef(env, loaderCls);
	if (loader != NULL) (*env)->DeleteLocalRef(env, loader);
	if (clsCls != NULL) (*env)->DeleteLocalRef(env, clsCls);
	if (viewCls != NULL) (*env)->DeleteLocalRef(env, viewCls);
	if (didAttach) {
		(*jvm)->DetachCurrentThread(jvm);
	}
	return rc;
}

static int onecatchReadClipboard(JavaVM *jvm, jobject view, jlong callbackId) {
	if (jvm == NULL || view == NULL) {
		return -1;
	}
	JNIEnv *env = NULL;
	int didAttach = 0;
	jint res = (*jvm)->GetEnv(jvm, (void **)&env, JNI_VERSION_1_6);
	if (res == JNI_EDETACHED) {
		if ((*jvm)->AttachCurrentThread(jvm, &env, NULL) != JNI_OK) {
			return -2;
		}
		didAttach = 1;
	} else if (res != JNI_OK) {
		return -3;
	}

	int rc = 0;
	jclass viewCls = NULL;
	jclass clsCls = NULL;
	jclass loaderCls = NULL;
	jobject loader = NULL;
	jstring nameStr = NULL;
	jclass pickerCls = NULL;

	viewCls = (*env)->GetObjectClass(env, view);
	if (viewCls == NULL) { rc = -4; goto done; }

	clsCls = (*env)->FindClass(env, "java/lang/Class");
	if (clsCls == NULL) { rc = -5; goto done; }

	jmethodID getLoaderMid = (*env)->GetMethodID(env, clsCls, "getClassLoader", "()Ljava/lang/ClassLoader;");
	if (getLoaderMid == NULL) { rc = -6; goto done; }

	loader = (*env)->CallObjectMethod(env, viewCls, getLoaderMid);
	if (loader == NULL || (*env)->ExceptionCheck(env)) { rc = -7; goto done; }

	loaderCls = (*env)->FindClass(env, "java/lang/ClassLoader");
	if (loaderCls == NULL) { rc = -8; goto done; }

	jmethodID loadClassMid = (*env)->GetMethodID(env, loaderCls, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;");
	if (loadClassMid == NULL) { rc = -9; goto done; }

	nameStr = (*env)->NewStringUTF(env, "com.openmodu.onecatch.mobile.PhotoPickerFragment");
	if (nameStr == NULL) { rc = -10; goto done; }

	pickerCls = (jclass)(*env)->CallObjectMethod(env, loader, loadClassMid, nameStr);
	if (pickerCls == NULL || (*env)->ExceptionCheck(env)) { rc = -11; goto done; }

	jmethodID readMid = (*env)->GetStaticMethodID(env, pickerCls, "readClipboard", "(Landroid/view/View;J)V");
	if (readMid == NULL || (*env)->ExceptionCheck(env)) { rc = -12; goto done; }

	(*env)->CallStaticVoidMethod(env, pickerCls, readMid, view, callbackId);
	if ((*env)->ExceptionCheck(env)) { rc = -13; goto done; }

done:
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionClear(env);
	}
	if (pickerCls != NULL) (*env)->DeleteLocalRef(env, pickerCls);
	if (nameStr != NULL) (*env)->DeleteLocalRef(env, nameStr);
	if (loaderCls != NULL) (*env)->DeleteLocalRef(env, loaderCls);
	if (loader != NULL) (*env)->DeleteLocalRef(env, loader);
	if (clsCls != NULL) (*env)->DeleteLocalRef(env, clsCls);
	if (viewCls != NULL) (*env)->DeleteLocalRef(env, viewCls);
	if (didAttach) {
		(*jvm)->DetachCurrentThread(jvm);
	}
	return rc;
}

static const char *onecatchGetUTF(JNIEnv *env, jstring s) {
	if (s == NULL) return NULL;
	return (*env)->GetStringUTFChars(env, s, NULL);
}

static void onecatchReleaseUTF(JNIEnv *env, jstring s, const char *c) {
	if (s != NULL && c != NULL) {
		(*env)->ReleaseStringUTFChars(env, s, c);
	}
}

static jsize onecatchArrayLen(JNIEnv *env, jbyteArray arr) {
	if (arr == NULL) return 0;
	return (*env)->GetArrayLength(env, arr);
}

static void onecatchCopyBytes(JNIEnv *env, jbyteArray arr, jsize len, void *dst) {
	if (arr == NULL || len <= 0 || dst == NULL) return;
	(*env)->GetByteArrayRegion(env, arr, 0, len, (jbyte *)dst);
}
*/
import "C"

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"unsafe"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/window"
)

type androidPickSession struct {
	images []pickedImage
	done   func([]pickedImage, string)
}

var (
	androidPickSeq      atomic.Int64
	androidPickMu       sync.Mutex
	androidPickSessions = map[int64]*androidPickSession{}

	androidClipSeq      atomic.Int64
	androidClipMu       sync.Mutex
	androidClipHandlers = map[int64]func(core.ClipboardData, error){}
)

// extractAndroidGioView retrieves the live android.view.View jobject backing
// Keel's window via the same reflection path used by syncSystemBars.
func extractAndroidGioView(w *window.Window) C.jobject {
	if w == nil {
		return 0
	}
	v := reflect.ValueOf(w)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return 0
	}
	winField := v.Elem().FieldByName("win")
	if !winField.IsValid() || winField.IsNil() || winField.Type() != reflect.TypeOf((*gioapp.Window)(nil)) {
		return 0
	}
	gioWin := *(*(*gioapp.Window))(unsafe.Pointer(winField.UnsafeAddr()))
	if gioWin == nil {
		return 0
	}
	driverField := reflect.ValueOf(gioWin).Elem().FieldByName("driver")
	if !driverField.IsValid() || driverField.IsNil() {
		return 0
	}
	// driver is an interface holding *gioapp.window; unwrap the concrete pointer.
	drvElem := driverField.Elem()
	if drvElem.Kind() != reflect.Pointer || drvElem.IsNil() {
		return 0
	}
	viewField := drvElem.Elem().FieldByName("view")
	if !viewField.IsValid() {
		return 0
	}
	return *(*C.jobject)(unsafe.Pointer(viewField.UnsafeAddr()))
}

func pickPlatformImages(win *window.Window, maxCount int, done func([]pickedImage, string)) {
	if maxCount <= 0 {
		done(nil, "")
		return
	}
	jvm := (*C.JavaVM)(unsafe.Pointer(gioapp.JavaVM()))
	view := extractAndroidGioView(win)
	if jvm == nil || view == 0 {
		done(nil, "无法打开系统相册，请稍后重试")
		return
	}
	id := androidPickSeq.Add(1)
	androidPickMu.Lock()
	androidPickSessions[id] = &androidPickSession{done: done}
	androidPickMu.Unlock()

	go func() {
		rc := C.onecatchPickImages(jvm, view, C.jlong(id), C.jint(maxCount))
		if rc != 0 {
			androidPickMu.Lock()
			sess := androidPickSessions[id]
			delete(androidPickSessions, id)
			androidPickMu.Unlock()
			if sess != nil && sess.done != nil {
				sess.done(nil, "打开系统相册失败")
			}
		}
	}()
}

//export Java_com_openmodu_onecatch_mobile_PhotoPickerFragment_nativeOnImagePicked
func Java_com_openmodu_onecatch_mobile_PhotoPickerFragment_nativeOnImagePicked(
	env *C.JNIEnv, _ C.jclass, callbackID C.jlong, jName C.jstring, jMime C.jstring, jData C.jbyteArray,
) {
	cName := C.onecatchGetUTF(env, jName)
	name := ""
	if cName != nil {
		name = C.GoString(cName)
		C.onecatchReleaseUTF(env, jName, cName)
	}
	cMime := C.onecatchGetUTF(env, jMime)
	mime := ""
	if cMime != nil {
		mime = C.GoString(cMime)
		C.onecatchReleaseUTF(env, jMime, cMime)
	}
	n := int(C.onecatchArrayLen(env, jData))
	var data []byte
	if n > 0 {
		data = make([]byte, n)
		C.onecatchCopyBytes(env, jData, C.jsize(n), unsafe.Pointer(&data[0]))
	}

	androidPickMu.Lock()
	if sess := androidPickSessions[int64(callbackID)]; sess != nil && len(data) > 0 {
		sess.images = append(sess.images, pickedImage{
			Name:     name,
			MIMEType: mime,
			Data:     data,
		})
	}
	androidPickMu.Unlock()
}

//export Java_com_openmodu_onecatch_mobile_PhotoPickerFragment_nativeOnPickDone
func Java_com_openmodu_onecatch_mobile_PhotoPickerFragment_nativeOnPickDone(
	env *C.JNIEnv, _ C.jclass, callbackID C.jlong, jErr C.jstring,
) {
	cErr := C.onecatchGetUTF(env, jErr)
	errMsg := ""
	if cErr != nil {
		errMsg = C.GoString(cErr)
		C.onecatchReleaseUTF(env, jErr, cErr)
	}
	androidPickMu.Lock()
	sess := androidPickSessions[int64(callbackID)]
	delete(androidPickSessions, int64(callbackID))
	androidPickMu.Unlock()
	if sess != nil && sess.done != nil {
		images := sess.images
		go sess.done(images, errMsg)
	}
}

// platformClipboardReader reads Android's system ClipboardManager on the main
// UI Looper thread using the foreground Activity context, avoiding Gio's
// background-JNI Looper failure on Android 10-15.
func platformClipboardReader(win *window.Window) core.ClipboardReader {
	if win == nil {
		return nil
	}
	return func(done func(core.ClipboardData, error)) {
		jvm := (*C.JavaVM)(unsafe.Pointer(gioapp.JavaVM()))
		view := extractAndroidGioView(win)
		if jvm == nil || view == 0 {
			done(core.ClipboardData{}, errors.New("android_clipboard_unavailable"))
			return
		}
		id := androidClipSeq.Add(1)
		androidClipMu.Lock()
		androidClipHandlers[id] = done
		androidClipMu.Unlock()

		go func() {
			rc := C.onecatchReadClipboard(jvm, view, C.jlong(id))
			if rc != 0 {
				androidClipMu.Lock()
				cb := androidClipHandlers[id]
				delete(androidClipHandlers, id)
				androidClipMu.Unlock()
				if cb != nil {
					cb(core.ClipboardData{}, errors.New("android_clipboard_invoke_failed"))
				}
			}
		}()
	}
}

//export Java_com_openmodu_onecatch_mobile_PhotoPickerFragment_nativeOnClipboardRead
func Java_com_openmodu_onecatch_mobile_PhotoPickerFragment_nativeOnClipboardRead(
	env *C.JNIEnv, _ C.jclass, callbackID C.jlong, jText C.jstring, jErr C.jstring,
) {
	cText := C.onecatchGetUTF(env, jText)
	text := ""
	if cText != nil {
		text = C.GoString(cText)
		C.onecatchReleaseUTF(env, jText, cText)
	}
	cErr := C.onecatchGetUTF(env, jErr)
	errMsg := ""
	if cErr != nil {
		errMsg = C.GoString(cErr)
		C.onecatchReleaseUTF(env, jErr, cErr)
	}
	androidClipMu.Lock()
	cb := androidClipHandlers[int64(callbackID)]
	delete(androidClipHandlers, int64(callbackID))
	androidClipMu.Unlock()
	if cb != nil {
		var err error
		if errMsg != "" {
			err = errors.New(errMsg)
		}
		go cb(core.ClipboardData{Text: text}, err)
	}
}
