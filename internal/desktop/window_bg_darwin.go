//go:build darwin

package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static int zwaiSystemPrefersDark(void) {
	@autoreleasepool {
		if (NSApp != nil) {
			NSAppearance *appearance = [NSApp effectiveAppearance];
			if (appearance != nil) {
				NSAppearanceName match = [appearance bestMatchFromAppearancesWithNames:@[
					NSAppearanceNameAqua,
					NSAppearanceNameDarkAqua,
				]];
				if (match != nil) {
					return [match isEqualToString:NSAppearanceNameDarkAqua] ? 1 : 0;
				}
			}
		}
		id style = [[NSUserDefaults standardUserDefaults] objectForKey:@"AppleInterfaceStyle"];
		if ([style isKindOfClass:[NSString class]] &&
			[(NSString *)style caseInsensitiveCompare:@"Dark"] == NSOrderedSame) {
			return 1;
		}
		return 0;
	}
}
*/
import "C"

var systemPrefersDark = func() bool {
	return C.zwaiSystemPrefersDark() != 0
}
