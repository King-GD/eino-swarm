// UTM's CLI can lose the guest exit status. Observe the one returned process
// until its terminal result, without replay on an AppleEvent failure.
#import <AppKit/AppKit.h>
#import <ScriptingBridge/ScriptingBridge.h>
#import "UTMScripting.h"

@interface Observer : NSObject <SBApplicationDelegate>
@property(strong) NSMutableArray *errors;
@end

@implementation Observer
- (id)eventDidFail:(const AppleEvent *)event withError:(NSError *)error {
    [self.errors addObject:@{@"code": @(error.code), @"domain": error.domain}];
    return nil;
}
@end

int main(void) {
    @autoreleasepool {
        Observer *observer = [Observer new];
        observer.errors = [NSMutableArray array];
        NSDictionary *result = @{};
        @try {
            NSData *input = [NSFileHandle.fileHandleWithStandardInput readDataToEndOfFile];
            NSDictionary *request = [NSJSONSerialization JSONObjectWithData:input options:0 error:NULL];
            NSUUID *uuid = [[NSUUID alloc] initWithUUIDString:request[@"vm_id"]];
            if (!uuid || ![request[@"action"] isEqual:@"exec"]) return 2;
            NSURL *url = [NSURL fileURLWithPath:@"/Applications/UTM.app"];
            UTMScriptingApplication *app = (UTMScriptingApplication *)[SBApplication applicationWithURL:url];
            app.delegate = observer;
            if (![app isRunning]) return 3;
            UTMScriptingVirtualMachine *vm = [app.virtualMachines objectWithID:uuid.UUIDString];
            if (![vm.id isEqual:uuid.UUIDString] || observer.errors.count) return 4;
            UTMScriptingGuestProcess *process = [vm executeAt:request[@"path"]
                withArguments:request[@"args"] withEnvironment:@[] usingInput:@""
                base64Encoding:YES outputCapturing:YES];
            NSTimeInterval end = NSProcessInfo.processInfo.systemUptime + 150;
            while (NSProcessInfo.processInfo.systemUptime < end && !observer.errors.count) {
                result = [process getResult] ?: @{};
                if ([result[@"exited"] boolValue]) break;
                [NSThread sleepForTimeInterval:0.2];
            }
        } @catch (NSException *exception) {
            [observer.errors addObject:exception.name];
        }
        NSDictionary *response = @{@"result": result, @"errors": observer.errors};
        NSData *data = [NSJSONSerialization dataWithJSONObject:response options:0 error:NULL];
        if (!data) return 5;
        [NSFileHandle.fileHandleWithStandardOutput writeData:data];
        return observer.errors.count || ![result[@"exited"] boolValue];
    }
}
