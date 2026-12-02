#import <Foundation/Foundation.h>

// Resolve the executable Launch Services will actually run. NSBundle accepts
// both binary and XML Info.plist files without loading any code from the app.
char *editorTodoXBundleExecutable(const char *path) {
    @autoreleasepool {
        NSString *bundlePath = [NSFileManager.defaultManager stringWithFileSystemRepresentation:path length:strlen(path)];
        NSString *executable = [NSBundle bundleWithPath:bundlePath].executablePath;
        return executable ? strdup(executable.fileSystemRepresentation) : NULL;
    }
}
