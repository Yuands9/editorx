#import <AppKit/AppKit.h>

// Resolve the executable Launch Services will actually run. NSBundle accepts
// both binary and XML Info.plist files without loading any code from the app.
char *editorTodoXBundleExecutable(const char *path) {
    @autoreleasepool {
        NSString *bundlePath = [NSFileManager.defaultManager stringWithFileSystemRepresentation:path length:strlen(path)];
        NSString *executable = [NSBundle bundleWithPath:bundlePath].executablePath;
        return executable ? strdup(executable.fileSystemRepresentation) : NULL;
    }
}

// A user may keep TodoX outside either Applications folder.
char *editorInstalledTodoXBundle(void) {
    @autoreleasepool {
        NSURL *url = [NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:@"io.github.yuands9.todox"];
        return url.isFileURL ? strdup(url.fileSystemRepresentation) : NULL;
    }
}

char *editorTodoXReplacementDirectory(const char *parent, char **message) {
    @autoreleasepool {
        NSURL *volume = [NSURL fileURLWithFileSystemRepresentation:parent isDirectory:YES relativeToURL:nil];
        NSError *error = nil;
        NSURL *dir = [NSFileManager.defaultManager URLForDirectory:NSItemReplacementDirectory
            inDomain:NSUserDomainMask appropriateForURL:volume create:YES error:&error];
        if (!dir) {
            *message = strdup((error.localizedDescription ?: @"无法创建临时导出目录").UTF8String);
            return NULL;
        }
        return strdup(dir.fileSystemRepresentation);
    }
}
