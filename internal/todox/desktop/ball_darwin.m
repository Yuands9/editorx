#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import "ball_darwin.h"

extern void todoXBallEvent(uintptr_t, int);
extern void todoXBallDrop(uintptr_t, void *, int);
static CGFloat desktopTop(void) { return NSMaxY(NSScreen.screens.firstObject.frame); }
static TXRect logicalRect(NSRect r) {
    CGFloat top = desktopTop();
    return (TXRect){lround(NSMinX(r)), lround(top-NSMaxY(r)), lround(NSMaxX(r)), lround(top-NSMinY(r))};
}
static NSRect cocoaRect(TXRect r) { return NSMakeRect(r.l, desktopTop()-r.b, r.r-r.l, r.b-r.t); }

@interface TXBallView : NSView
@property uintptr_t token;
@property (strong) NSTrackingArea *area;
@property (strong) NSTimer *timer;
@property (strong) NSBitmapImageRep *bitmap;
@property (strong) NSColor *handleColor;
@end
@implementation TXBallView
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (void)updateTrackingAreas {
    if (self.area) [self removeTrackingArea:self.area];
    [super updateTrackingAreas];
    self.area = [[NSTrackingArea alloc] initWithRect:NSZeroRect
      options:NSTrackingMouseEnteredAndExited|NSTrackingActiveAlways|NSTrackingInVisibleRect
      owner:self userInfo:nil];
    [self addTrackingArea:self.area];
}
- (void)send:(int)action { if (self.token) todoXBallEvent(self.token,action); }
- (void)mouseEntered:(NSEvent *)event { [self send:TXEnter]; }
- (void)mouseExited:(NSEvent *)event { [self send:TXExit]; }
- (void)mouseDown:(NSEvent *)event { [self send:event.clickCount == 2 ? TXDoubleDown : TXDown]; }
- (void)mouseDragged:(NSEvent *)event { [self send:TXDrag]; }
- (void)mouseUp:(NSEvent *)event { [self send:TXUp]; }
- (void)rightMouseUp:(NSEvent *)event { [self send:TXMenu]; }
- (void)faceTick:(NSTimer *)timer { [self send:TXFace]; }
- (void)singleClick { [self send:TXSingle]; }
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)sender {
    if (!(sender.draggingSourceOperationMask & NSDragOperationCopy)) return NSDragOperationNone;
    [self send:TXFilesOver];
    return NSDragOperationCopy;
}
- (void)draggingExited:(id<NSDraggingInfo>)sender { [self send:TXFilesLeave]; }
- (BOOL)performDragOperation:(id<NSDraggingInfo>)sender {
    NSArray<NSURL *> *urls = [sender.draggingPasteboard readObjectsForClasses:@[NSURL.class]
        options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
    NSMutableArray<NSString *> *paths = [NSMutableArray array];
    for (NSURL *url in urls) {
        if (url.fileURL && url.path.length) [paths addObject:url.path];
    }
    [self send:TXFilesLeave];
    if (!self.token || !paths.count) return NO;
    NSData *data = [NSJSONSerialization dataWithJSONObject:paths options:0 error:NULL];
    if (!data.length) return NO;
    todoXBallDrop(self.token, (void *)data.bytes, (int)data.length);
    return YES;
}
- (void)showPreview { [self send:TXHover]; }
- (void)hideDock { [self send:TXHide]; }
- (void)displaysChanged:(NSNotification *)note { [self send:TXScreenChange]; }
- (void)wake:(NSNotification *)note { [self send:TXWake]; }
- (void)drawRect:(NSRect)dirty {
    if (self.handleColor) {
        [self.handleColor setFill];
        [[NSBezierPath bezierPathWithRoundedRect:self.bounds xRadius:2 yRadius:2] fill];
    } else if (self.bitmap) {
        [self.bitmap drawInRect:self.bounds];
    }
}
@end

TXBall tx_create(uintptr_t token) {
    if (!NSThread.isMainThread || !NSScreen.screens.count) return NULL;
    NSPanel *panel = [[NSPanel alloc] initWithContentRect:NSMakeRect(0,0,54,54)
        styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel
        backing:NSBackingStoreBuffered defer:NO];
    if (!panel) return NULL;
    panel.releasedWhenClosed = NO;
    panel.hidesOnDeactivate = NO;
    panel.opaque = NO;
    panel.backgroundColor = NSColor.clearColor;
    panel.hasShadow = NO;
    panel.level = NSFloatingWindowLevel;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces|NSWindowCollectionBehaviorFullScreenAuxiliary;
    TXBallView *view = [[TXBallView alloc] initWithFrame:panel.contentView.bounds];
    panel.contentView = view;
    view.token = token;
    [view registerForDraggedTypes:@[NSPasteboardTypeFileURL]];
    [[NSNotificationCenter defaultCenter] addObserver:view selector:@selector(displaysChanged:) name:NSApplicationDidChangeScreenParametersNotification object:nil];
    [[NSNotificationCenter defaultCenter] addObserver:view selector:@selector(wake:) name:NSSystemClockDidChangeNotification object:nil];
    [NSWorkspace.sharedWorkspace.notificationCenter addObserver:view selector:@selector(wake:) name:NSWorkspaceDidWakeNotification object:nil];
    return (__bridge_retained void*)panel;
}
static NSPanel *window(TXBall p) { return (__bridge NSPanel*)p; }
static TXBallView *view(TXBall p) { return (TXBallView*)window(p).contentView; }
void tx_destroy(TXBall p) {
    NSPanel *panel = (__bridge_transfer NSPanel*)p;
    TXBallView *v = (TXBallView*)panel.contentView;
    v.token = 0;
    [v.timer invalidate]; v.timer = nil;
    [NSObject cancelPreviousPerformRequestsWithTarget:v];
    [NSNotificationCenter.defaultCenter removeObserver:v];
    [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:v];
    [panel orderOut:nil];
    if (v.area) { [v removeTrackingArea:v.area]; v.area = nil; }
    v.bitmap = nil;
    panel.contentView = nil;
    [panel close];
}
void tx_show(TXBall p, int visible) {
    if (visible) [window(p) orderFrontRegardless];
    else [window(p) orderOut:nil];
}
void tx_frame(TXBall p, TXRect r) { [window(p) setFrame:cocoaRect(r) display:NO]; }
void tx_opacity(TXBall p, double opacity) { window(p).alphaValue = opacity; }
int tx_scale(TXBall p) { return MAX(1,MIN(3,lround(window(p).backingScaleFactor))); }
void tx_handle(TXBall p, int light) {
    view(p).handleColor = [NSColor colorWithWhite:light ? .34 : .76 alpha:.8];
    view(p).needsDisplay = YES;
}
void tx_paint(TXBall p, const void *pixels, int size) {
    TXBallView *v = view(p);
    v.handleColor = nil;
    if (v.bitmap.pixelsWide != size) {
        v.bitmap = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL pixelsWide:size pixelsHigh:size bitsPerSample:8
           samplesPerPixel:4 hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace
           bitmapFormat:NSBitmapFormatAlphaFirst|NSBitmapFormatThirtyTwoBitLittleEndian bytesPerRow:size*4 bitsPerPixel:32];
    }
    if (v.bitmap.bitmapData) memcpy(v.bitmap.bitmapData, pixels, (size_t)size*size*4);
    v.needsDisplay = YES;
}
void tx_timer(TXBall p, int ms) {
    TXBallView *v = view(p);
    [v.timer invalidate]; v.timer = nil;
    if (ms > 0) {
        v.timer = [NSTimer timerWithTimeInterval:ms/1000. target:v selector:@selector(faceTick:) userInfo:nil repeats:YES];
        [NSRunLoop.mainRunLoop addTimer:v.timer forMode:NSRunLoopCommonModes];
    }
}
void tx_defer(TXBall p, int event, int ms) {
    TXBallView *v = view(p);
    SEL sel = event == TXHover ? @selector(showPreview) : @selector(hideDock);
    [NSObject cancelPreviousPerformRequestsWithTarget:v selector:sel object:nil];
    if (ms > 0) [v performSelector:sel withObject:nil afterDelay:ms/1000. inModes:@[NSRunLoopCommonModes]];
}
void tx_click_timer(TXBall p, int pending) {
    TXBallView *v = view(p);
    SEL sel = @selector(singleClick);
    [NSObject cancelPreviousPerformRequestsWithTarget:v selector:sel object:nil];
    if (pending) [v performSelector:sel withObject:nil afterDelay:NSEvent.doubleClickInterval inModes:@[NSRunLoopCommonModes]];
}
int tx_contains(TXBall p) {
    return window(p).visible && NSPointInRect(NSEvent.mouseLocation, window(p).frame);
}
TXPoint tx_cursor(void) {
    NSPoint point = NSEvent.mouseLocation;
    return (TXPoint){lround(point.x), lround(desktopTop()-point.y)};
}
TXScreen tx_screen(TXPoint pt, uint32_t display) {
    NSPoint pointer = NSMakePoint(pt.x,desktopTop()-pt.y);
    NSScreen *found = NSScreen.mainScreen;
    for (NSScreen *screen in NSScreen.screens) {
        if (display && [screen.deviceDescription[@"NSScreenNumber"] unsignedIntValue] == display) { found=screen; break; }
        if (NSPointInRect(pointer,screen.frame)) found=screen;
    }
    return (TXScreen){logicalRect(found.visibleFrame), [found.deviceDescription[@"NSScreenNumber"] unsignedIntValue]};
}
static NSWindow *preview(const char *name) {
    NSString *title = [NSString stringWithUTF8String:name];
    for (NSWindow *w in NSApp.windows) if ([w.title isEqualToString:title]) return w;
    return nil;
}
int tx_preview_bounds(const char *name, TXRect *r) {
    NSWindow *w=preview(name); if (!w) return 0;
    *r=logicalRect(w.frame); return 1;
}
void tx_preview_frame(const char *name, TXRect r) { [preview(name) setFrame:cocoaRect(r) display:YES]; }
void tx_preview_round(const char *name, int radius) {
    NSWindow *w = preview(name);
    w.opaque = NO; w.backgroundColor = NSColor.clearColor;
    w.contentView.wantsLayer = YES;
    w.contentView.layer.cornerRadius = radius; w.contentView.layer.masksToBounds = YES;
}
int tx_preview_contains(const char *name) {
    NSWindow *w=preview(name); return w.visible && NSPointInRect(NSEvent.mouseLocation, w.frame);
}
