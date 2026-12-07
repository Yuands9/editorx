#import <AppKit/AppKit.h>
#import <QuartzCore/CAMetalLayer.h>
#import <WebKit/WebKit.h>
#include "probe.h"

window_sample sample_editor_window(void) {
    NSWindow *window = NSApp.keyWindow;
    NSView *root = window.contentView;
    NSVisualEffectView *effect = nil;
    NSView *surface = nil;
    WKWebView *web = nil;
    for (NSView *child in root.subviews) {
        if ([child isKindOfClass:NSVisualEffectView.class]) {
            effect = (NSVisualEffectView *)child;
        } else if ([child.layer isKindOfClass:CAMetalLayer.class]) {
            surface = child;
        } else if ([child isKindOfClass:WKWebView.class] && !child.hidden) {
            web = (WKWebView *)child;
        }
    }
    window_sample s = {0};
    s.number = (int)window.windowNumber;
    s.reduced = NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceTransparency;
    if (effect && surface) {
        s.layers = [root.subviews indexOfObject:effect] < [root.subviews indexOfObject:surface] &&
            NSEqualRects(effect.frame, root.bounds) && NSEqualRects(surface.frame, root.bounds) &&
            effect.material == NSVisualEffectMaterialSidebar && effect.blendingMode == NSVisualEffectBlendingModeBehindWindow && !surface.layer.opaque && !root.layer.opaque && !window.opaque;
        s.active = !effect.hidden;
        s.dark = [effect.appearance.name isEqualToString:NSAppearanceNameDarkAqua];
    }
    NSButton *close = [window standardWindowButton:NSWindowCloseButton];
    NSButton *mini = [window standardWindowButton:NSWindowMiniaturizeButton];
    NSButton *zoom = [window standardWindowButton:NSWindowZoomButton];
    s.buttons = close && mini && zoom && ![close isHiddenOrHasHiddenAncestor] && ![mini isHiddenOrHasHiddenAncestor] && ![zoom isHiddenOrHasHiddenAncestor];
    NSPoint sidebar = [root convertPoint:NSMakePoint(12, NSMidY(root.bounds)) toView:root.superview];
    s.canvasHit = root && [root hitTest:sidebar] == root;
    if (web && !NSIsEmptyRect(web.bounds)) {
        NSPoint center = [web convertPoint:NSMakePoint(NSMidX(web.bounds), NSMidY(web.bounds)) toView:root.superview];
        NSView *hit = [root hitTest:center];
        s.webHit = hit == web || [hit isDescendantOf:web];
    }
    return s;
}
