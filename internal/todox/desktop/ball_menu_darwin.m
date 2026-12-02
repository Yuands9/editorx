#import <AppKit/AppKit.h>
#include <stdbool.h>

@interface TXBallContextMenu : NSMenu
@property(nonatomic) NSInteger chosen;
@end

@implementation TXBallContextMenu
- (void)pick:(NSMenuItem *)sender { self.chosen = sender.tag; }
@end

void *tx_menu_create(void) {
    TXBallContextMenu *menu = [[TXBallContextMenu alloc] initWithTitle:@"TodoX"];
    menu.autoenablesItems = NO;
    return (__bridge_retained void *)menu;
}

void tx_menu_add(void *handle, int action, const char *title, bool disabled, bool separator) {
    @autoreleasepool {
        TXBallContextMenu *menu = (__bridge TXBallContextMenu *)handle;
        if (separator) [menu addItem:[NSMenuItem separatorItem]];
        NSMenuItem *item = [menu addItemWithTitle:[NSString stringWithUTF8String:title]
                                          action:@selector(pick:) keyEquivalent:@""];
        item.tag = action;
        item.target = menu;
        item.enabled = !disabled;
    }
}

int tx_menu_show(void *handle) {
    @autoreleasepool {
        TXBallContextMenu *menu = (__bridge_transfer TXBallContextMenu *)handle;
        [menu popUpMenuPositioningItem:nil atLocation:NSEvent.mouseLocation inView:nil];
        return (int)menu.chosen;
    }
}
