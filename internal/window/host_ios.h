#pragma once
void runeRun(void);
void runeWake(void);
void runeSetInput(int active, int secure, int multiline, double x, double y, double h, int epoch);
void runeCopy(const char *s);
char *runePaste(void);
void runePresent(const unsigned char *rgba, int w, int h, int x0, int y0, int x1, int y1);
