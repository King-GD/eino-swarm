#include <stdint.h>
void zwaiRecoverySnapshot(void *window, uint64_t request);
void zwaiRecoveryEvaluate(void *window, const char *script);
void zwaiPresentedFrameAfterProbe(void *window, uint64_t request);
void desktopSnapshotResult(uint64_t request, int status);
