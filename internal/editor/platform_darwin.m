#import <AppKit/AppKit.h>
#import <CoreServices/CoreServices.h>
extern void editorMacSessionLocked(void);
static id lockObserver, sessionObserver, sleepObserver;

void editorWatchSession(void) {
    if (lockObserver) return;
    void (^lock)(NSNotification *) = ^(NSNotification *note) { editorMacSessionLocked(); };
    lockObserver = [[NSDistributedNotificationCenter defaultCenter] addObserverForName:@"com.apple.screenIsLocked"
        object:nil queue:[NSOperationQueue mainQueue] usingBlock:lock];
    NSNotificationCenter *center = NSWorkspace.sharedWorkspace.notificationCenter;
    sessionObserver = [center addObserverForName:NSWorkspaceSessionDidResignActiveNotification
        object:nil queue:[NSOperationQueue mainQueue] usingBlock:lock];
    sleepObserver = [center addObserverForName:NSWorkspaceWillSleepNotification
        object:nil queue:[NSOperationQueue mainQueue] usingBlock:lock];
}
void editorStopWatchingSession(void) {
    if (!lockObserver) return;
    [[NSDistributedNotificationCenter defaultCenter] removeObserver:lockObserver];
    NSNotificationCenter *center = NSWorkspace.sharedWorkspace.notificationCenter;
    [center removeObserver:sessionObserver];
    [center removeObserver:sleepObserver];
    lockObserver = sessionObserver = sleepObserver = nil;
}
void editorZoom(void) {
    NSWindow *window = NSApp.keyWindow;
    if (window && !window.isZoomed) [window zoom:nil];
}
int editorTrash(const char *path) {
    @autoreleasepool {
        NSFileManager *manager = [NSFileManager defaultManager];
        NSString *name = [manager stringWithFileSystemRepresentation:path length:strlen(path)];
        NSError *error = nil;
        return [manager trashItemAtURL:[NSURL fileURLWithPath:name] resultingItemURL:nil error:&error] ? 0 : (int)error.code;
    }
}
int editorRegisterBundle(void) {
    @autoreleasepool {
        return LSRegisterURL((CFURLRef)NSBundle.mainBundle.bundleURL, true);
    }
}
