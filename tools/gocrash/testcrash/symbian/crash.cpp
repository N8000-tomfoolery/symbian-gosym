// testcrash: a write to address 8, through a function that is not inlined (it shows in the report's lr); or the same
// write done by ROM code (Mem::Copy in euser.dll), so that the report names a ROM file.
#include <e32std.h>

extern "C" __attribute__((noinline)) void tc_crash(int aValue)
	{
	*(volatile int*)8 = aValue;
	}

extern "C" void tc_crash_rom(int aValue)
	{
	Mem::Copy((TAny*)8, &aValue, sizeof aValue);
	}
