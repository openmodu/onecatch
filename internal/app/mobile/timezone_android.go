//go:build android

package mobile

/*
#include <jni.h>
#include <stdlib.h>
#include <string.h>

static int onecatchGetTimezone(JavaVM *jvm, char *idBuf, int idBufLen, int *offsetSecOut) {
	if (jvm == NULL || idBuf == NULL || idBufLen <= 0 || offsetSecOut == NULL) {
		return -1;
	}
	idBuf[0] = '\0';
	*offsetSecOut = 0;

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
	jclass tzCls = NULL;
	jobject tzObj = NULL;
	jstring idStr = NULL;

	tzCls = (*env)->FindClass(env, "java/util/TimeZone");
	if (tzCls == NULL) { rc = -4; goto done; }

	jmethodID getDefMid = (*env)->GetStaticMethodID(env, tzCls, "getDefault", "()Ljava/util/TimeZone;");
	if (getDefMid == NULL) { rc = -5; goto done; }

	tzObj = (*env)->CallStaticObjectMethod(env, tzCls, getDefMid);
	if (tzObj == NULL || (*env)->ExceptionCheck(env)) { rc = -6; goto done; }

	jmethodID getIdMid = (*env)->GetMethodID(env, tzCls, "getID", "()Ljava/lang/String;");
	if (getIdMid != NULL) {
		idStr = (jstring)(*env)->CallObjectMethod(env, tzObj, getIdMid);
		if (idStr != NULL && !(*env)->ExceptionCheck(env)) {
			const char *utf = (*env)->GetStringUTFChars(env, idStr, NULL);
			if (utf != NULL) {
				strncpy(idBuf, utf, (size_t)(idBufLen - 1));
				idBuf[idBufLen - 1] = '\0';
				(*env)->ReleaseStringUTFChars(env, idStr, utf);
			}
		}
	}

	jmethodID getOffMid = (*env)->GetMethodID(env, tzCls, "getRawOffset", "()I");
	if (getOffMid != NULL) {
		jint ms = (*env)->CallIntMethod(env, tzObj, getOffMid);
		if (!(*env)->ExceptionCheck(env)) {
			*offsetSecOut = (int)(ms / 1000);
		}
	}

done:
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionClear(env);
	}
	if (idStr != NULL) (*env)->DeleteLocalRef(env, idStr);
	if (tzObj != NULL) (*env)->DeleteLocalRef(env, tzObj);
	if (tzCls != NULL) (*env)->DeleteLocalRef(env, tzCls);
	if (didAttach) {
		(*jvm)->DetachCurrentThread(jvm);
	}
	return rc;
}
*/
import "C"

import (
	"strings"
	"time"
	_ "time/tzdata"
	"unsafe"

	gioapp "github.com/dyike/keel/gio/app"
)

// syncLocalTimezone initializes Go's time.Local from Android's default TimeZone
// because Android has no /etc/localtime and Go otherwise falls back to UTC.
func syncLocalTimezone() {
	jvm := (*C.JavaVM)(unsafe.Pointer(gioapp.JavaVM()))
	if jvm == nil {
		return
	}
	var idBuf [128]C.char
	var offsetSec C.int
	if C.onecatchGetTimezone(jvm, &idBuf[0], C.int(len(idBuf)), &offsetSec) != 0 {
		return
	}
	tzID := strings.TrimSpace(C.GoString(&idBuf[0]))
	if tzID != "" {
		if loc, err := time.LoadLocation(tzID); err == nil && loc != nil {
			time.Local = loc
			return
		}
	}
	if offsetSec != 0 {
		name := tzID
		if name == "" {
			name = "Local"
		}
		time.Local = time.FixedZone(name, int(offsetSec))
	}
}
