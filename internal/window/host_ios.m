#import <UIKit/UIKit.h>
#import <IOSurface/IOSurfaceRef.h>
#import <QuartzCore/QuartzCore.h>
#include "host_ios.h"
#include "_cgo_export.h"

// Kinds, as in window.go.
enum { kMove = 5, kDown = 7, kUp = 8, kCancel = 9 };

@class RuneView;
static RuneView *theView;

// RuneField is an unseen text view. It brings the keyboard and input methods; whatever lands in
// it is passed on and cleared, but for one space that gives the delete key something to delete.
@interface RuneField : UITextView <UITextViewDelegate>
@property BOOL quiet; // while the app has already dealt with the text
@end

@interface RuneView : UIView
@property RuneField *field;
@property CADisplayLink *link;
@property UITouch *touch;
@property double keyboard;
@property int epoch;
@property int timer;
@property BOOL typing;
- (void)wake;
- (void)layoutChanged;
@end

static NSString *keyName(UIKeyboardHIDUsage code) {
	switch (code) {
	case UIKeyboardHIDUsageKeyboardReturnOrEnter: case UIKeyboardHIDUsageKeypadEnter: return @"Enter";
	case UIKeyboardHIDUsageKeyboardEscape: return @"Escape";
	case UIKeyboardHIDUsageKeyboardDeleteOrBackspace: return @"Backspace";
	case UIKeyboardHIDUsageKeyboardTab: return @"Tab";
	case UIKeyboardHIDUsageKeyboardDeleteForward: return @"Delete";
	case UIKeyboardHIDUsageKeyboardHome: return @"Home";
	case UIKeyboardHIDUsageKeyboardEnd: return @"End";
	case UIKeyboardHIDUsageKeyboardPageUp: return @"PageUp";
	case UIKeyboardHIDUsageKeyboardPageDown: return @"PageDown";
	case UIKeyboardHIDUsageKeyboardLeftArrow: return @"ArrowLeft";
	case UIKeyboardHIDUsageKeyboardRightArrow: return @"ArrowRight";
	case UIKeyboardHIDUsageKeyboardUpArrow: return @"ArrowUp";
	case UIKeyboardHIDUsageKeyboardDownArrow: return @"ArrowDown";
	default: return nil;
	}
}

// press passes on a hardware key that is not plain typing. typing says a field has the keyboard.
static BOOL press(UIPress *p, BOOL typing) {
	UIKey *key = p.key;
	if (!key) return NO;
	UIKeyModifierFlags m = key.modifierFlags;
	BOOL command = (m & (UIKeyModifierCommand | UIKeyModifierControl)) != 0;
	NSString *name = keyName(key.keyCode), *text = @"";
	if (!name) {
		if (typing && !command) return NO; // it arrives as text
		name = key.charactersIgnoringModifiers;
		if (name.length == 0 || [name characterAtIndex:0] < 0x20 || [name hasPrefix:@"UIKey"]) return NO;
		if (!command) text = key.characters;
	}
	runeKey((char *)name.UTF8String, (char *)text.UTF8String, (m & UIKeyModifierShift) != 0, (m & UIKeyModifierControl) != 0,
		(m & UIKeyModifierAlternate) != 0, (m & UIKeyModifierCommand) != 0);
	[theView wake];
	return YES;
}

@implementation RuneField
- (void)clear {
	self.text = @" ";
	self.selectedRange = NSMakeRange(1, 0);
}
- (BOOL)textView:(UITextView *)v shouldChangeTextInRange:(NSRange)r replacementText:(NSString *)s {
	if (self.markedTextRange) return YES;
	if (s.length == 0) {
		runeKey("Backspace", "", 0, 0, 0, 0);
	} else if ([s isEqualToString:@"\n"]) {
		runeKey("Enter", "", 0, 0, 0, 0);
	} else {
		return YES; // textViewDidChange tells composing from typing
	}
	[theView wake];
	return NO;
}
- (void)textViewDidChange:(UITextView *)v {
	if (self.quiet) return;
	NSString *s = self.text;
	if ([s hasPrefix:@" "]) s = [s substringFromIndex:1];
	if (self.markedTextRange) {
		runeText((char *)s.UTF8String, 1);
	} else {
		if (s.length) runeText((char *)s.UTF8String, 0);
		else runeText("", 1);
		[self clear];
	}
	[theView wake];
}
- (void)pressesBegan:(NSSet<UIPress *> *)presses withEvent:(UIPressesEvent *)event {
	for (UIPress *p in presses) {
		if (!self.markedTextRange && press(p, YES)) return;
	}
	[super pressesBegan:presses withEvent:event];
}
- (BOOL)canPerformAction:(SEL)action withSender:(id)sender { return NO; }
@end

@implementation RuneView
- (instancetype)initWithFrame:(CGRect)frame {
	self = [super initWithFrame:frame];
	self.opaque = YES;
	self.layer.contentsGravity = kCAGravityTopLeft;
	self.field = [[RuneField alloc] initWithFrame:CGRectMake(0, 0, 1, 20)];
	self.field.alpha = 0.011; // UIKit ignores fully clear views
	self.field.delegate = self.field;
	self.field.userInteractionEnabled = NO;
	self.field.autocorrectionType = UITextAutocorrectionTypeNo;
	self.field.autocapitalizationType = UITextAutocapitalizationTypeNone;
	self.field.spellCheckingType = UITextSpellCheckingTypeNo;
	self.field.smartQuotesType = UITextSmartQuotesTypeNo;
	self.field.smartDashesType = UITextSmartDashesTypeNo;
	self.field.smartInsertDeleteType = UITextSmartInsertDeleteTypeNo;
	self.field.inputAssistantItem.leadingBarButtonGroups = @[];
	self.field.inputAssistantItem.trailingBarButtonGroups = @[];
	[self addSubview:self.field];
	[self.field clear];
	self.link = [CADisplayLink displayLinkWithTarget:self selector:@selector(tick)];
	if (@available(iOS 15.0, *)) self.link.preferredFrameRateRange = CAFrameRateRangeMake(60, 120, 120);
	[self.link addToRunLoop:NSRunLoop.mainRunLoop forMode:NSRunLoopCommonModes];
	UIPanGestureRecognizer *scroll = [[UIPanGestureRecognizer alloc] initWithTarget:self action:@selector(scrolled:)];
	scroll.allowedScrollTypesMask = UIScrollTypeMaskAll;
	scroll.allowedTouchTypes = @[]; // trackpads and mice only; fingers come as touches
	[self addGestureRecognizer:scroll];
	NSNotificationCenter *n = NSNotificationCenter.defaultCenter;
	[n addObserver:self selector:@selector(keyboardMoved:) name:UIKeyboardWillChangeFrameNotification object:nil];
	[n addObserver:self selector:@selector(wake) name:UIApplicationDidBecomeActiveNotification object:nil];
	return self;
}
- (void)tick {
	double wait = runeFrame();
	if (wait >= 0 && wait < 0.02) return;
	self.link.paused = YES;
	int timer = ++self.timer;
	if (wait > 0) {
		dispatch_after(dispatch_time(DISPATCH_TIME_NOW, wait * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
			if (timer == self.timer) [self wake];
		});
	}
}
- (void)wake {
	self.timer++;
	self.link.paused = NO;
}
- (void)layoutChanged {
	if (!self.window) return;
	CGSize s = self.bounds.size;
	UIEdgeInsets in = self.safeAreaInsets;
	double scale = self.window.screen.nativeScale;
	self.layer.contentsScale = scale;
	runeLayout(s.width, s.height, scale, in.left, in.top, in.right, MAX(in.bottom, self.keyboard),
		self.traitCollection.userInterfaceStyle == UIUserInterfaceStyleDark);
	[self wake];
}
- (void)layoutSubviews { [super layoutSubviews]; [self layoutChanged]; }
- (void)safeAreaInsetsDidChange { [super safeAreaInsetsDidChange]; [self layoutChanged]; }
- (void)traitCollectionDidChange:(UITraitCollection *)was { [super traitCollectionDidChange:was]; [self layoutChanged]; }
- (void)keyboardMoved:(NSNotification *)n {
	CGRect r = [n.userInfo[UIKeyboardFrameEndUserInfoKey] CGRectValue];
	r = [self convertRect:r fromCoordinateSpace:self.window.screen.coordinateSpace];
	self.keyboard = MAX(self.bounds.size.height - r.origin.y, 0);
	[self layoutChanged];
}
- (void)send:(int)kind touch:(UITouch *)t {
	CGPoint p = [t locationInView:self];
	runeTouch(kind, p.x, p.y);
	[self wake];
}
- (void)touchesBegan:(NSSet<UITouch *> *)touches withEvent:(UIEvent *)event {
	if (self.touch) return;
	self.touch = touches.anyObject;
	[self send:kDown touch:self.touch];
}
- (void)touchesMoved:(NSSet<UITouch *> *)touches withEvent:(UIEvent *)event {
	if (self.touch && [touches containsObject:self.touch]) [self send:kMove touch:self.touch];
}
- (void)touchesEnded:(NSSet<UITouch *> *)touches withEvent:(UIEvent *)event {
	if (!self.touch || ![touches containsObject:self.touch]) return;
	UITouch *t = self.touch;
	self.touch = nil;
	[self send:kUp touch:t];
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 50 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
		if (self.typing && !self.field.isFirstResponder) [self.field becomeFirstResponder]; // it was dismissed
	});
}
- (void)touchesCancelled:(NSSet<UITouch *> *)touches withEvent:(UIEvent *)event {
	if (!self.touch || ![touches containsObject:self.touch]) return;
	UITouch *t = self.touch;
	self.touch = nil;
	[self send:kCancel touch:t];
}
- (void)scrolled:(UIPanGestureRecognizer *)g {
	CGPoint d = [g translationInView:self], p = [g locationInView:self];
	[g setTranslation:CGPointZero inView:self];
	runeWheel(p.x, p.y, -d.x, -d.y);
	[self wake];
}
- (BOOL)canBecomeFirstResponder { return YES; }
- (void)pressesBegan:(NSSet<UIPress *> *)presses withEvent:(UIPressesEvent *)event {
	for (UIPress *p in presses) {
		if (press(p, NO)) return;
	}
	[super pressesBegan:presses withEvent:event];
}
@end

@interface RuneController : UIViewController
@end
@implementation RuneController
- (void)loadView { self.view = theView = [[RuneView alloc] initWithFrame:UIScreen.mainScreen.bounds]; }
- (void)viewDidAppear:(BOOL)animated { [super viewDidAppear:animated]; [theView becomeFirstResponder]; }
@end

@interface RuneScene : UIResponder <UIWindowSceneDelegate>
@property(nonatomic) UIWindow *window;
@end
@implementation RuneScene
- (void)scene:(UIScene *)scene willConnectToSession:(UISceneSession *)session options:(UISceneConnectionOptions *)options {
	self.window = [[UIWindow alloc] initWithWindowScene:(UIWindowScene *)scene];
	self.window.rootViewController = [RuneController new];
	[self.window makeKeyAndVisible];
}
@end

@interface RuneDelegate : UIResponder <UIApplicationDelegate>
@end
@implementation RuneDelegate
- (UISceneConfiguration *)application:(UIApplication *)app configurationForConnectingSceneSession:(UISceneSession *)session options:(UISceneConnectionOptions *)options {
	UISceneConfiguration *c = [[UISceneConfiguration alloc] initWithName:nil sessionRole:session.role];
	c.delegateClass = RuneScene.class;
	return c;
}
@end

void runeRun(void) {
	@autoreleasepool {
		char *argv[] = {"rune", NULL};
		UIApplicationMain(1, argv, nil, NSStringFromClass(RuneDelegate.class));
	}
}

void runeWake(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ [theView wake]; });
}

// The runtime calls the rest from inside a frame, on the main thread.

void runeSetInput(int active, int secure, int multiline, double x, double y, double h, int epoch) {
	RuneField *f = theView.field;
	theView.typing = active != 0;
	f.frame = CGRectMake(x, y, 1, h > 0 ? h : 20);
	if (epoch != theView.epoch) {
		theView.epoch = epoch;
		f.quiet = YES;
		[f unmarkText];
		[f clear];
		f.quiet = NO;
	}
	UIReturnKeyType ret = multiline ? UIReturnKeyDefault : UIReturnKeyDone;
	BOOL changed = f.secureTextEntry != (secure != 0) || f.returnKeyType != ret;
	f.secureTextEntry = secure != 0;
	f.returnKeyType = ret;
	if (active && !f.isFirstResponder) {
		[f clear];
		[f becomeFirstResponder];
	} else if (!active && f.isFirstResponder) {
		[f resignFirstResponder];
		[theView becomeFirstResponder];
	} else if (active && changed) {
		[f reloadInputViews];
	}
}

void runeCopy(const char *s) { UIPasteboard.generalPasteboard.string = @(s); }

char *runePaste(void) {
	NSString *s = UIPasteboard.generalPasteboard.string;
	return strdup(s ? s.UTF8String : "");
}

// Buffers shared with the window server. Each remembers which part of it is out of date.
static struct { IOSurfaceRef ref; int x0, y0, x1, y1; } buffers[4];
static int count, width, height;

void runePresent(const unsigned char *rgba, int w, int h, int x0, int y0, int x1, int y1) {
	if (w != width || h != height) {
		for (int i = 0; i < count; i++) CFRelease(buffers[i].ref);
		count = 0, width = w, height = h;
	}
	for (int i = 0; i < count; i++) {
		if (buffers[i].x1 <= buffers[i].x0) {
			buffers[i].x0 = x0, buffers[i].y0 = y0, buffers[i].x1 = x1, buffers[i].y1 = y1;
		} else {
			buffers[i].x0 = MIN(buffers[i].x0, x0), buffers[i].y0 = MIN(buffers[i].y0, y0);
			buffers[i].x1 = MAX(buffers[i].x1, x1), buffers[i].y1 = MAX(buffers[i].y1, y1);
		}
	}
	int at = 0;
	while (at < count && IOSurfaceIsInUse(buffers[at].ref)) at++;
	if (at == 4) at = 0;
	if (at == count) {
		NSDictionary *props = @{(id)kIOSurfaceWidth: @(w), (id)kIOSurfaceHeight: @(h), (id)kIOSurfaceBytesPerElement: @4,
			(id)kIOSurfacePixelFormat: @((uint32_t)'BGRA')};
		IOSurfaceRef ref = IOSurfaceCreate((__bridge CFDictionaryRef)props);
		if (!ref) return;
		CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
		CFPropertyListRef list = CGColorSpaceCopyPropertyList(space);
		IOSurfaceSetValue(ref, CFSTR("IOSurfaceColorSpace"), list);
		CFRelease(list);
		CFRelease(space);
		buffers[at].ref = ref;
		buffers[at].x0 = buffers[at].y0 = 0, buffers[at].x1 = w, buffers[at].y1 = h;
		count++;
	}
	IOSurfaceRef ref = buffers[at].ref;
	IOSurfaceLock(ref, 0, NULL);
	size_t stride = IOSurfaceGetBytesPerRow(ref);
	unsigned char *base = IOSurfaceGetBaseAddress(ref);
	for (int y = buffers[at].y0; y < buffers[at].y1; y++) {
		const uint32_t *src = (const uint32_t *)rgba + (size_t)y * w;
		uint32_t *dst = (uint32_t *)(base + y * stride);
		for (int x = buffers[at].x0; x < buffers[at].x1; x++) {
			uint32_t c = src[x];
			dst[x] = 0xff000000 | (c & 0xff) << 16 | (c & 0xff00) | (c >> 16 & 0xff);
		}
	}
	IOSurfaceUnlock(ref, 0, NULL);
	buffers[at].x1 = buffers[at].x0;
	[CATransaction begin];
	[CATransaction setDisableActions:YES];
	theView.layer.contents = (__bridge id)ref;
	[CATransaction commit];
}
