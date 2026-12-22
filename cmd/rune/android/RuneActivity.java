package app.rune.host;

import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.res.Configuration;
import android.graphics.Insets;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.Choreographer;
import android.view.InputDevice;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.Surface;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.view.View;
import android.view.Window;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.view.inputmethod.BaseInputConnection;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import android.view.inputmethod.InputMethodManager;
import java.nio.charset.StandardCharsets;

/** Shows a Rune app, whose Go code lives in libapp.so, on a full-screen surface. */
public class RuneActivity extends Activity {
    static native void start(byte[] files, byte[] cache);
    static native void attach(RuneActivity activity);
    static native void surface(Surface surface);
    static native void resized(double w, double h, double scale, double left, double top, double right, double bottom, boolean dark);
    static native double frame();
    static native void pointer(int kind, double x, double y, double dx, double dy, boolean touch);
    static native boolean key(byte[] name, byte[] text, boolean shift, boolean ctrl, boolean alt, boolean meta);
    static native void text(byte[] text, boolean composing);

    // Kinds, as in window.go.
    static final int MOVE = 5, LEAVE = 6, DOWN = 7, UP = 8, CANCEL = 9, WHEEL = 10;

    static boolean started;
    final Handler handler = new Handler(Looper.getMainLooper());
    RuneView view;

    @Override
    protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        requestWindowFeature(Window.FEATURE_NO_TITLE);
        getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        if (Build.VERSION.SDK_INT >= 30) {
            getWindow().setDecorFitsSystemWindows(false);
        }
        getWindow().setStatusBarColor(0);
        getWindow().setNavigationBarColor(0);
        if (!started) {
            started = true;
            System.loadLibrary("app");
            start(utf8(getFilesDir().getPath()), utf8(getCacheDir().getPath()));
        }
        attach(this);
        view = new RuneView(this);
        setContentView(view);
        view.requestFocus();
    }

    @Override
    protected void onResume() {
        super.onResume();
        view.wake();
    }

    @Override
    public void onConfigurationChanged(Configuration c) {
        super.onConfigurationChanged(c);
        view.measureUp();
    }

    @Override
    public void onBackPressed() {
        if (key(utf8("Escape"), utf8(""), false, false, false, false)) {
            view.wake();
        } else {
            moveTaskToBack(true);
        }
    }

    static byte[] utf8(String s) {
        return s.getBytes(StandardCharsets.UTF_8);
    }

    // The app calls these.

    void wakeSoon() {
        handler.post(() -> view.wake());
    }

    void copy(byte[] s) {
        ClipData d = ClipData.newPlainText("", new String(s, StandardCharsets.UTF_8));
        ((ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE)).setPrimaryClip(d);
    }

    byte[] paste() {
        ClipData d = ((ClipboardManager) getSystemService(Context.CLIPBOARD_SERVICE)).getPrimaryClip();
        return utf8(d == null || d.getItemCount() == 0 ? "" : d.getItemAt(0).coerceToText(this).toString());
    }

    void input(boolean active, boolean secure, boolean multiline, boolean restart) {
        InputMethodManager m = (InputMethodManager) getSystemService(Context.INPUT_METHOD_SERVICE);
        boolean changed = view.typing != active || view.secure != secure || view.multiline != multiline;
        view.typing = active;
        view.secure = secure;
        view.multiline = multiline;
        if (changed || restart) {
            view.composing = ""; // the app has dealt with it
            m.restartInput(view);
        }
        if (active) {
            m.showSoftInput(view, 0);
        } else {
            m.hideSoftInputFromWindow(view.getWindowToken(), 0);
        }
    }

    void quit() {
        finishAndRemoveTask();
        handler.post(() -> System.exit(0));
    }

    class RuneView extends SurfaceView implements SurfaceHolder.Callback, Choreographer.FrameCallback {
        boolean typing, secure, multiline;
        String composing = "";
        boolean ready, scheduled;
        int finger = -1;
        final Runnable later = this::wake;
        double left, top, right, bottom;
        float downX, downY;

        RuneView(Context c) {
            super(c);
            getHolder().addCallback(this);
            setFocusable(true);
            setFocusableInTouchMode(true);
            if (Build.VERSION.SDK_INT >= 26) {
                setDefaultFocusHighlightEnabled(false);
            }
        }

        void wake() {
            if (!scheduled && ready) {
                scheduled = true;
                Choreographer.getInstance().postFrameCallback(this);
            }
        }

        @Override
        public void doFrame(long nanos) {
            scheduled = false;
            handler.removeCallbacks(later);
            if (!ready) {
                return;
            }
            double wait = frame();
            if (wait >= 0 && wait < 0.02) {
                wake();
            } else if (wait >= 0) {
                handler.postDelayed(later, (long) (wait * 1000) + 1);
            }
        }

        @Override
        public void surfaceCreated(SurfaceHolder h) {}

        @Override
        public void surfaceChanged(SurfaceHolder h, int format, int w, int height) {
            surface(h.getSurface());
            ready = true;
            measureUp();
        }

        @Override
        public void surfaceDestroyed(SurfaceHolder h) {
            ready = false;
            surface(null);
        }

        void measureUp() {
            double scale = getResources().getDisplayMetrics().density;
            int night = getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK;
            boolean dark = night == Configuration.UI_MODE_NIGHT_YES;
            if (getWidth() > 0) {
                resized(getWidth() / scale, getHeight() / scale, scale, left / scale, top / scale, right / scale, bottom / scale, dark);
            }
            int light = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
            int flags = View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION;
            setSystemUiVisibility(dark ? flags : flags | light);
            if (Build.VERSION.SDK_INT >= 30 && getWindow().getInsetsController() != null) {
                int bars = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;
                getWindow().getInsetsController().setSystemBarsAppearance(dark ? 0 : bars, bars);
            }
            wake();
        }

        @Override
        public WindowInsets onApplyWindowInsets(WindowInsets in) {
            if (Build.VERSION.SDK_INT >= 30) {
                Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                left = i.left;
                top = i.top;
                right = i.right;
                bottom = i.bottom;
            } else {
                left = in.getSystemWindowInsetLeft();
                top = in.getSystemWindowInsetTop();
                right = in.getSystemWindowInsetRight();
                bottom = in.getSystemWindowInsetBottom();
            }
            measureUp();
            return in;
        }

        void reopenKeyboard() {
            if (typing) {
                ((InputMethodManager) getSystemService(Context.INPUT_METHOD_SERVICE)).showSoftInput(this, 0);
            }
        }

        void send(int kind, MotionEvent e, int i, double dx, double dy) {
            double scale = getResources().getDisplayMetrics().density;
            pointer(kind, e.getX(i) / scale, e.getY(i) / scale, dx, dy, e.getToolType(i) != MotionEvent.TOOL_TYPE_MOUSE);
            wake();
        }

        @Override
        public boolean onTouchEvent(MotionEvent e) {
            int i = e.getActionIndex();
            switch (e.getActionMasked()) {
                case MotionEvent.ACTION_DOWN:
                    finger = e.getPointerId(i);
                    downX = e.getX(i);
                    downY = e.getY(i);
                    send(DOWN, e, i, 0, 0);
                    break;
                case MotionEvent.ACTION_MOVE:
                    if (e.findPointerIndex(finger) >= 0) {
                        send(MOVE, e, e.findPointerIndex(finger), 0, 0);
                    }
                    break;
                case MotionEvent.ACTION_POINTER_UP:
                case MotionEvent.ACTION_UP:
                    if (e.getPointerId(i) == finger) {
                        finger = -1;
                        send(UP, e, i, 0, 0);
                        double slop = 8 * getResources().getDisplayMetrics().density;
                        if (typing && Math.hypot(e.getX(i) - downX, e.getY(i) - downY) < slop) {
                            handler.postDelayed(this::reopenKeyboard, 50); // it may have been dismissed
                        }
                    }
                    break;
                case MotionEvent.ACTION_CANCEL:
                    finger = -1;
                    send(CANCEL, e, 0, 0, 0);
                    break;
                default:
            }
            return true;
        }

        @Override
        public boolean onGenericMotionEvent(MotionEvent e) {
            if (!e.isFromSource(InputDevice.SOURCE_CLASS_POINTER)) {
                return super.onGenericMotionEvent(e);
            }
            switch (e.getActionMasked()) {
                case MotionEvent.ACTION_HOVER_MOVE:
                    send(MOVE, e, 0, 0, 0);
                    return true;
                case MotionEvent.ACTION_HOVER_EXIT:
                    send(LEAVE, e, 0, 0, 0);
                    return true;
                case MotionEvent.ACTION_SCROLL:
                    send(WHEEL, e, 0, e.getAxisValue(MotionEvent.AXIS_HSCROLL), -e.getAxisValue(MotionEvent.AXIS_VSCROLL));
                    return true;
                default:
                    return super.onGenericMotionEvent(e);
            }
        }

        boolean press(String name, String text, KeyEvent e) {
            boolean used = e == null
                ? key(utf8(name), utf8(text), false, false, false, false)
                : key(utf8(name), utf8(text), e.isShiftPressed(), e.isCtrlPressed(), e.isAltPressed(), e.isMetaPressed());
            wake();
            return used;
        }

        @Override
        public boolean onKeyDown(int code, KeyEvent e) {
            String name = name(code);
            String text = "";
            if (name == null) {
                int c = e.getUnicodeChar(e.getMetaState() & ~KeyEvent.META_CTRL_MASK & ~KeyEvent.META_META_MASK);
                if (c < 0x20 || (c & 0x80000000) != 0) {
                    return super.onKeyDown(code, e);
                }
                name = new String(Character.toChars(c));
                if (!e.isCtrlPressed() && !e.isMetaPressed()) {
                    text = name;
                }
            } else if (name.equals(" ")) {
                text = " ";
            }
            return press(name, text, e) || super.onKeyDown(code, e);
        }

        String name(int code) {
            switch (code) {
                case KeyEvent.KEYCODE_ENTER:
                case KeyEvent.KEYCODE_NUMPAD_ENTER:
                case KeyEvent.KEYCODE_DPAD_CENTER: return "Enter";
                case KeyEvent.KEYCODE_ESCAPE: return "Escape";
                case KeyEvent.KEYCODE_DEL: return "Backspace";
                case KeyEvent.KEYCODE_FORWARD_DEL: return "Delete";
                case KeyEvent.KEYCODE_TAB: return "Tab";
                case KeyEvent.KEYCODE_SPACE: return " ";
                case KeyEvent.KEYCODE_MOVE_HOME: return "Home";
                case KeyEvent.KEYCODE_MOVE_END: return "End";
                case KeyEvent.KEYCODE_PAGE_UP: return "PageUp";
                case KeyEvent.KEYCODE_PAGE_DOWN: return "PageDown";
                case KeyEvent.KEYCODE_DPAD_LEFT: return "ArrowLeft";
                case KeyEvent.KEYCODE_DPAD_RIGHT: return "ArrowRight";
                case KeyEvent.KEYCODE_DPAD_UP: return "ArrowUp";
                case KeyEvent.KEYCODE_DPAD_DOWN: return "ArrowDown";
                default: return null;
            }
        }

        @Override
        public boolean onCheckIsTextEditor() {
            return typing;
        }

        @Override
        public InputConnection onCreateInputConnection(EditorInfo info) {
            if (!typing) {
                return null;
            }
            info.inputType = InputType.TYPE_CLASS_TEXT
                | (secure ? InputType.TYPE_TEXT_VARIATION_PASSWORD : InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS)
                | (multiline ? InputType.TYPE_TEXT_FLAG_MULTI_LINE : 0);
            info.imeOptions = EditorInfo.IME_FLAG_NO_EXTRACT_UI | EditorInfo.IME_FLAG_NO_FULLSCREEN
                | (multiline ? EditorInfo.IME_ACTION_NONE : EditorInfo.IME_ACTION_DONE);
            return new BaseInputConnection(this, false) {
                void put(String s, boolean more) {
                    composing = more ? s : "";
                    text(utf8(s), more);
                    wake();
                }

                @Override
                public boolean commitText(CharSequence s, int cursor) {
                    if (s.toString().equals("\n")) {
                        finishComposingText();
                        press("Enter", "", null);
                    } else {
                        put(s.toString(), false);
                    }
                    return true;
                }

                @Override
                public boolean setComposingText(CharSequence s, int cursor) {
                    put(s.toString(), true);
                    return true;
                }

                @Override
                public boolean finishComposingText() {
                    if (!composing.isEmpty()) {
                        put(composing, false);
                    }
                    return true;
                }

                @Override
                public boolean deleteSurroundingText(int before, int after) {
                    for (int i = 0; i < before; i++) {
                        press("Backspace", "", null);
                    }
                    for (int i = 0; i < after; i++) {
                        press("Delete", "", null);
                    }
                    return true;
                }

                @Override
                public boolean performEditorAction(int action) {
                    press("Enter", "", null);
                    return true;
                }
            };
        }
    }
}
