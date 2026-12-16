#include <hal.h>
extern "C" int ht_free_kb(void) { TInt v = 0; HAL::Get(HAL::EMemoryRAMFree, v); return v / 1024; }
