#import <AppKit/AppKit.h>
#import <Security/Security.h>

// Add exactly once. Two editor instances opening different data directories
// must never replace the wrapping key used by the other instance.
int editorx_add_wrapping_key(const void *key, size_t length) {
    @autoreleasepool {
        NSDictionary *attributes = @{
            (id)kSecClass: (id)kSecClassGenericPassword,
            (id)kSecAttrService: @"com.yuands9.editorx",
            (id)kSecAttrAccount: @"account-wrapping-key-v1",
            (id)kSecValueData: [NSData dataWithBytes:key length:length]
        };
        OSStatus status = SecItemAdd((CFDictionaryRef)attributes, NULL);
        return status == errSecDuplicateItem ? 0 : (int)status;
    }
}

long editorx_copy_password(const char *input, size_t length) {
    @autoreleasepool {
        NSPasteboard *board = [NSPasteboard generalPasteboard];
        NSString *value = [[NSString alloc] initWithBytes:input length:length encoding:NSUTF8StringEncoding];
        if (!value) return -1;
        NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
        BOOL prepared = [item setString:value forType:NSPasteboardTypeString]
            && [item setData:[NSData data] forType:@"org.nspasteboard.ConcealedType"]
            && [item setData:[NSData data] forType:@"org.nspasteboard.TransientType"];
        [value release];
        if (prepared) [board clearContents];
        BOOL written = prepared && [board writeObjects:@[item]];
        [item release];
        return written ? [board changeCount] : -1;
    }
}
int editorx_clear_password(long generation) {
    @autoreleasepool {
        NSPasteboard *board = [NSPasteboard generalPasteboard];
        if ([board changeCount] == generation) [board clearContents];
        return [board changeCount] != generation;
    }
}
