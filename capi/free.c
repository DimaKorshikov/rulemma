#include <stdlib.h>

#ifdef _WIN32
__declspec(dllexport)
#else
__attribute__((visibility("default")))
#endif
void rulemma_free_str(char* p) {
    if (p != NULL) {
        free(p);
    }
}
