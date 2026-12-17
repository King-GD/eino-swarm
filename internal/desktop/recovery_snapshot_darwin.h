#include <stdint.h>
#include <CoreGraphics/CoreGraphics.h>
enum { zwaiPresentedSampleWidth = 480, zwaiPresentedSampleHeight = 270 };
int zwaiCopyPresentedSamples(CGImageRef image, unsigned char **out, int *width, int *height);
int zwaiVerifyRecoveryImage(uint64_t request, CGImageRef image);
void zwaiRecoverySnapshot(void *window, uint64_t request);
void zwaiRecoveryEvaluate(void *window, const char *script);
void zwaiPresentedFrameAfterProbe(void *window, uint64_t request);
int desktopSnapshotPaint(uint64_t request, unsigned char *edge, unsigned char *body);
void desktopSnapshotResult(uint64_t request, int status);
