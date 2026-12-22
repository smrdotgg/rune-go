#include <android/log.h>
#include <android/native_window_jni.h>
#include <jni.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include "host_android.h"
#include "_cgo_export.h"

// The Java half is cmd/rune/android/RuneActivity.java.

static JavaVM *vm;
static jobject activity;
static jmethodID wake, copy, paste, input, quit;
static ANativeWindow *window;

#define NATIVE(ret, name) JNIEXPORT ret JNICALL Java_app_rune_host_RuneActivity_##name

static int width, height; // of the window's buffers

jint JNI_OnLoad(JavaVM *v, void *reserved) {
	vm = v;
	return JNI_VERSION_1_6;
}

// bytes copies a Java byte array into a C string.
static char *bytes(JNIEnv *env, jbyteArray a) {
	jsize n = (*env)->GetArrayLength(env, a);
	char *s = malloc(n + 1);
	(*env)->GetByteArrayRegion(env, a, 0, n, (jbyte *)s);
	s[n] = 0;
	return s;
}

// logs sends what the app prints to the system log, line by line.
static void *logs(void *arg) {
	FILE *f = fdopen((int)(intptr_t)arg, "r");
	char line[4000];
	while (fgets(line, sizeof line, f)) {
		line[strcspn(line, "\n")] = 0;
		__android_log_write(ANDROID_LOG_INFO, "Rune", line);
	}
	return NULL;
}

NATIVE(void, start)(JNIEnv *env, jclass c, jbyteArray files, jbyteArray cache) {
	int fd[2];
	pthread_t t;
	if (pipe(fd) == 0) {
		dup2(fd[1], 1);
		dup2(fd[1], 2);
		pthread_create(&t, NULL, logs, (void *)(intptr_t)fd[0]);
	}
	char *f = bytes(env, files), *k = bytes(env, cache);
	runeStart(f, k);
	free(f);
	free(k);
}

NATIVE(void, attach)(JNIEnv *env, jclass c, jobject a) {
	if (activity) (*env)->DeleteGlobalRef(env, activity);
	activity = (*env)->NewGlobalRef(env, a);
	wake = (*env)->GetMethodID(env, c, "wakeSoon", "()V");
	copy = (*env)->GetMethodID(env, c, "copy", "([B)V");
	paste = (*env)->GetMethodID(env, c, "paste", "()[B");
	input = (*env)->GetMethodID(env, c, "input", "(ZZZZ)V");
	quit = (*env)->GetMethodID(env, c, "quit", "()V");
}

NATIVE(void, surface)(JNIEnv *env, jclass c, jobject s) {
	if (window) ANativeWindow_release(window);
	width = height = 0;
	window = s ? ANativeWindow_fromSurface(env, s) : NULL;
	if (window) runeExpose();
}

NATIVE(void, resized)(JNIEnv *env, jclass c, jdouble w, jdouble h, jdouble scale, jdouble left, jdouble top, jdouble right, jdouble bottom, jboolean dark) {
	runeLayout(w, h, scale, left, top, right, bottom, dark);
}

NATIVE(jdouble, frame)(JNIEnv *env, jclass c) { return runeFrame(); }

NATIVE(void, pointer)(JNIEnv *env, jclass c, jint kind, jdouble x, jdouble y, jdouble dx, jdouble dy, jboolean touch) {
	runePointer(kind, x, y, dx, dy, touch);
}

NATIVE(jboolean, key)(JNIEnv *env, jclass c, jbyteArray name, jbyteArray text, jboolean shift, jboolean ctrl, jboolean alt, jboolean meta) {
	char *n = bytes(env, name), *t = bytes(env, text);
	int used = runeKey(n, t, shift, ctrl, alt, meta);
	free(n);
	free(t);
	return used != 0;
}

NATIVE(void, text)(JNIEnv *env, jclass c, jbyteArray text, jboolean composing) {
	char *t = bytes(env, text);
	runeText(t, composing);
	free(t);
}

static JNIEnv *attached(void) {
	JNIEnv *env = NULL;
	if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) == JNI_EDETACHED) (*vm)->AttachCurrentThread(vm, &env, NULL);
	return env;
}

void runeCall(int what, int a, int b, int c, int d) {
	JNIEnv *env = attached();
	switch (what) {
	case RUNE_WAKE: (*env)->CallVoidMethod(env, activity, wake); break;
	case RUNE_INPUT: (*env)->CallVoidMethod(env, activity, input, (jboolean)a, (jboolean)b, (jboolean)c, (jboolean)d); break;
	case RUNE_QUIT: (*env)->CallVoidMethod(env, activity, quit); break;
	}
}

void runeCopy(const char *s, int n) {
	JNIEnv *env = attached();
	jbyteArray a = (*env)->NewByteArray(env, n);
	(*env)->SetByteArrayRegion(env, a, 0, n, (const jbyte *)s);
	(*env)->CallVoidMethod(env, activity, copy, a);
	(*env)->DeleteLocalRef(env, a);
}

char *runePaste(void) {
	JNIEnv *env = attached();
	jbyteArray a = (*env)->CallObjectMethod(env, activity, paste);
	char *s = bytes(env, a);
	(*env)->DeleteLocalRef(env, a);
	return s;
}

void runePresent(const unsigned char *rgba, int w, int h, int x0, int y0, int x1, int y1) {
	if (!window) return;
	if (width != w || height != h) { // the window's own size says nothing of its buffers'
		ANativeWindow_setBuffersGeometry(window, w, h, WINDOW_FORMAT_RGBA_8888);
		width = w;
		height = h;
	}
	ANativeWindow_Buffer buf;
	ARect r = {x0, y0, x1, y1}; // grows to whatever else this buffer is missing
	if (ANativeWindow_lock(window, &buf, &r) != 0) return;
	int right = r.right < buf.width ? r.right : buf.width, bottom = r.bottom < buf.height ? r.bottom : buf.height;
	if (right > w) right = w;
	if (bottom > h) bottom = h;
	int left = r.left < 0 ? 0 : r.left;
	for (int y = r.top < 0 ? 0 : r.top; y < bottom && left < right; y++)
		memcpy((char *)buf.bits + ((size_t)y * buf.stride + left) * 4, rgba + ((size_t)y * w + left) * 4, (size_t)(right - left) * 4);
	ANativeWindow_unlockAndPost(window);
}
