#import <Cocoa/Cocoa.h>
#import <CoreImage/CoreImage.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <dlfcn.h>

// Access through NSClassFromString after dlopen so older macOS installations
// can still start the desktop app. Only the system picker supplies a filter.
// Selection, ownership and the latest frame are confined to the main queue.
API_AVAILABLE(macos(14.0))
@interface ZWRealtimeShare : NSObject <SCContentSharingPickerObserver, SCStreamOutput, SCStreamDelegate>
@property(nonatomic, copy) NSString *token;
@property(nonatomic, retain) SCContentSharingPicker *picker;
@property(nonatomic, retain) SCStream *stream;
@property(nonatomic, retain) NSString *frame;
@property(nonatomic, retain) CIContext *context;
@property(nonatomic) double lastRead;
@property(nonatomic) BOOL ready;
- (void)finish;
- (void)checkLease;
@end

static ZWRealtimeShare *currentShare API_AVAILABLE(macos(14.0));

@implementation ZWRealtimeShare
- (void)dealloc {
    [_token release];
    [_frame release];
    [_picker release];
    [_stream release];
    [_context release];
    [super dealloc];
}

- (void)finish {
    if (currentShare != self) return;
    [self.picker removeObserver:self];
    self.picker.active = NO;
    [self.stream removeStreamOutput:self type:SCStreamOutputTypeScreen error:NULL];
    [self.stream stopCaptureWithCompletionHandler:nil];
    self.frame = nil;
    self.stream = nil;
    currentShare = nil;
    [self autorelease];
}

// The page can disappear without sending a final "stop".
- (void)checkLease {
    if (currentShare != self) return;
    if (NSProcessInfo.processInfo.systemUptime - self.lastRead > 15) {
        [self finish];
        return;
    }
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC),
        dispatch_get_main_queue(), ^{ [self checkLease]; });
}

- (void)contentSharingPicker:(SCContentSharingPicker *)picker didCancelForStream:(SCStream *)stream {
    dispatch_async(dispatch_get_main_queue(), ^{ if (!self.stream) [self finish]; });
}
- (void)contentSharingPickerStartDidFailWithError:(NSError *)error {
    dispatch_async(dispatch_get_main_queue(), ^{ [self finish]; });
}
- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
    dispatch_async(dispatch_get_main_queue(), ^{ [self finish]; });
}
- (void)contentSharingPicker:(SCContentSharingPicker *)picker didUpdateWithFilter:(SCContentFilter *)filter forStream:(SCStream *)stream {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (currentShare != self || self.stream) return;
        CGSize size = filter.contentRect.size;
        if (size.width < 1 || size.height < 1) { [self finish]; return; }
        CGFloat ratio = MIN(1.0, 1024.0 / MAX(size.width, size.height));
        SCStreamConfiguration *config = [[NSClassFromString(@"SCStreamConfiguration") new] autorelease];
        config.width = MAX(2, round(size.width * ratio));
        config.height = MAX(2, round(size.height * ratio));
        config.minimumFrameInterval = CMTimeMake(1, 1);
        config.queueDepth = 3;
        config.capturesAudio = NO;
        config.showsCursor = YES;
        self.context = [CIContext contextWithOptions:nil];
        self.stream = [[[NSClassFromString(@"SCStream") alloc] initWithFilter:filter configuration:config delegate:self] autorelease];
        dispatch_queue_t frames = dispatch_queue_create("zwai.call.screen", DISPATCH_QUEUE_SERIAL);
        BOOL added = [self.stream addStreamOutput:self type:SCStreamOutputTypeScreen sampleHandlerQueue:frames error:NULL];
        dispatch_release(frames);
        if (!added) { [self finish]; return; }
        [self.stream startCaptureWithCompletionHandler:^(NSError *error) {
            dispatch_async(dispatch_get_main_queue(), ^{
                if (error) [self finish];
                else self.ready = YES;
            });
        }];
    });
}

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sample ofType:(SCStreamOutputType)type {
    if (type != SCStreamOutputTypeScreen || !CMSampleBufferIsValid(sample)) return;
    CVPixelBufferRef buffer = CMSampleBufferGetImageBuffer(sample);
    if (!buffer) return;
    @autoreleasepool {
        CIImage *image = [CIImage imageWithCVPixelBuffer:buffer];
        CGColorSpaceRef rgb = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        NSData *jpeg = [self.context JPEGRepresentationOfImage:image colorSpace:rgb
            options:@{(NSString *)kCGImageDestinationLossyCompressionQuality:@0.76}];
        CGColorSpaceRelease(rgb);
        if (jpeg.length == 0 || jpeg.length > 1024 * 1024) return;
        NSString *uri = [@"data:image/jpeg;base64," stringByAppendingString:[jpeg base64EncodedStringWithOptions:0]];
        dispatch_async(dispatch_get_main_queue(), ^{
            if (currentShare == self && stream == self.stream) self.frame = uri;
        });
    }
}
@end

API_AVAILABLE(macos(14.0))
static NSString *zwaiShareCommand(NSString *action, NSString *token) {
    if ([action isEqualToString:@"start"]) {
        static dispatch_once_t once;
        dispatch_once(&once, ^{
            dlopen("/System/Library/Frameworks/ScreenCaptureKit.framework/ScreenCaptureKit", RTLD_LAZY | RTLD_LOCAL);
        });
        SCContentSharingPicker *picker = [NSClassFromString(@"SCContentSharingPicker") sharedPicker];
        if (!picker || currentShare) return @"unavailable";
        currentShare = [ZWRealtimeShare new];
        currentShare.token = token;
        currentShare.picker = picker;
        currentShare.lastRead = NSProcessInfo.processInfo.systemUptime;
        [currentShare checkLease];
        SCContentSharingPickerConfiguration *options = [[NSClassFromString(@"SCContentSharingPickerConfiguration") new] autorelease];
        options.allowedPickerModes = SCContentSharingPickerModeSingleDisplay | SCContentSharingPickerModeSingleWindow | SCContentSharingPickerModeSingleApplication;
        options.allowsChangingSelectedContent = NO;
        picker.defaultConfiguration = options;
        [picker addObserver:currentShare];
        picker.active = YES;
        [picker present];
        return @"pending";
    }
    if (![currentShare.token isEqualToString:token]) return @"ended";
    currentShare.lastRead = NSProcessInfo.processInfo.systemUptime;
    if ([action isEqualToString:@"stop"]) {
        [currentShare finish];
        return @"ok";
    }
    if (!currentShare.ready) return @"pending";
    if ([action isEqualToString:@"frame"]) return currentShare.frame ?: @"pending";
    return @"ok";
}

char *zwaiRealtimeScreen(const char *action, const char *token) {
    __block char *result = NULL;
    void (^process)(void) = ^{
        @autoreleasepool {
            if (@available(macOS 14.0, *)) {
                result = strdup(zwaiShareCommand([NSString stringWithUTF8String:action],
                    [NSString stringWithUTF8String:token]).UTF8String);
            }
        }
    };
    if (NSThread.isMainThread) process();
    else dispatch_sync(dispatch_get_main_queue(), process);
    return result ?: strdup("unavailable");
}
