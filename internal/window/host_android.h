#pragma once
#include <android/native_window.h>
void runeCall(int what, int a, int b, int c, int d);
void runeCopy(const char *s, int n);
char *runePaste(void);
void runePresent(const unsigned char *rgba, int w, int h, int x0, int y0, int x1, int y1);
enum { RUNE_WAKE, RUNE_INPUT, RUNE_QUIT };
