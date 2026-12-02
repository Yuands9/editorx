package desktop

/*
#include <stdlib.h>
#include <stdbool.h>
void *tx_menu_create(void);
void tx_menu_add(void *menu, int action, const char *title, bool disabled, bool separator);
int tx_menu_show(void *menu);
*/
import "C"

import "unsafe"

// PopupBallMenu runs on the AppKit application thread.
func PopupBallMenu(items []BallMenuItem) Action {
	menu := C.tx_menu_create()
	for _, item := range items {
		title := C.CString(item.Title)
		C.tx_menu_add(menu, C.int(item.Action), title, C.bool(item.Disabled), C.bool(item.Action == HideBall))
		C.free(unsafe.Pointer(title))
	}
	return Action(C.tx_menu_show(menu))
}
