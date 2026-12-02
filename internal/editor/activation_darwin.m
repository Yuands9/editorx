#import <AppKit/AppKit.h>

extern void editorMacLaunchFile(uintptr_t handle, const char *path);

@interface EditorXLaunchDelegate : NSObject <NSApplicationDelegate> {
@public
    uintptr_t handle;
    BOOL finished;
}
@end

@implementation EditorXLaunchDelegate
- (void)application:(NSApplication *)sender openURLs:(NSArray<NSURL *> *)urls {
    for (NSURL *url in urls)
        if (url.isFileURL) editorMacLaunchFile(handle, url.fileSystemRepresentation);
}
- (BOOL)application:(NSApplication *)sender openFile:(NSString *)file {
    editorMacLaunchFile(handle, file.fileSystemRepresentation);
    return YES;
}
- (void)application:(NSApplication *)sender openFiles:(NSArray<NSString *> *)files {
    for (NSString *file in files) editorMacLaunchFile(handle, file.fileSystemRepresentation);
    [sender replyToOpenOrPrint:NSApplicationDelegateReplySuccess];
}
- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    finished = YES;
}
@end

// AppKit sends the initial document event before applicationDidFinishLaunching.
// Receive it before choosing between opening windows and forwarding to a peer.
int editorCollectLaunchFiles(uintptr_t handle) {
    @autoreleasepool {
        if (![NSThread isMainThread] || ![NSBundle.mainBundle.bundleURL.pathExtension isEqualToString:@"app"])
            return 1;
        NSApplication *app = NSApplication.sharedApplication;
        EditorXLaunchDelegate *delegate = [[EditorXLaunchDelegate alloc] init];
        delegate->handle = handle;
        app.delegate = delegate;
        [app finishLaunching];
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:8];
        while (!delegate->finished && deadline.timeIntervalSinceNow > 0) {
            @autoreleasepool {
                NSEvent *event = [app nextEventMatchingMask:NSEventMaskAny
                    untilDate:[NSDate dateWithTimeIntervalSinceNow:0.05]
                    inMode:NSDefaultRunLoopMode dequeue:YES];
                if (event) [app sendEvent:event];
            }
        }
        BOOL finished = delegate->finished;
        app.delegate = nil;
        [delegate release];
        return finished;
    }
}
