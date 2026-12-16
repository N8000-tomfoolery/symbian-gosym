// gosym: the user side of gosym kernel drivers (runtime/kernel/gokern.h) for gosym/symbian/kdriver: channels to a
// driver by name, and HAL functions of a group that a driver serves. Native backend; channels belong to the Go thread.
#include <e32std.h>
#include <e32svr.h>
#include "gokern.h"

static const TInt KMaxChannels = 8;
static RGoKern gChannels[KMaxChannels];
static TBool gUsed[KMaxChannels];

// Loads the driver and opens a channel: a handle 0..7, or a Symbian error.
extern "C" int gs_kd_open(const char* aName, int aLen)
	{
	TInt h = 0;
	while (h < KMaxChannels && gUsed[h])
		h++;
	if (h == KMaxChannels)
		return KErrOverflow;
	TBuf<KMaxKernelName> name;
	if (aLen > name.MaxLength())
		return KErrBadName;
	name.Copy(TPtrC8((const TUint8*)aName, aLen));
	TInt r = gChannels[h].Open(name);
	if (r != KErrNone)
		return r;
	gUsed[h] = ETrue;
	return h;
	}

extern "C" void gs_kd_close(int aHandle)
	{
	if (aHandle >= 0 && aHandle < KMaxChannels && gUsed[aHandle])
		{
		gChannels[aHandle].Close();
		gUsed[aHandle] = EFalse;
		}
	}

extern "C" int gs_kd_call(int aHandle, int aFunction, const void* aIn, int aInLen, void* aOut, int aOutMax, int* aOutLen)
	{
	*aOutLen = 0;
	if (aHandle < 0 || aHandle >= KMaxChannels || !gUsed[aHandle])
		return KErrBadHandle;
	TPtrC8 in((const TUint8*)aIn, aInLen);
	TPtr8 out((TUint8*)aOut, 0, aOutMax);
	TInt r = gChannels[aHandle].Call(aFunction, in, out);
	*aOutLen = out.Length();
	return r;
	}

extern "C" int gs_kd_hal(int aGroup, int aFunction, const void* aIn, int aInLen, void* aOut, int aOutMax, int* aOutLen)
	{
	TPtrC8 in((const TUint8*)aIn, aInLen);
	TPtr8 out((TUint8*)aOut, 0, aOutMax);
	TInt r = UserSvr::HalFunction(aGroup, aFunction, (TAny*)&in, (TAny*)&out);
	*aOutLen = out.Length();
	return r;
	}

// ROM facts that user code can read without a driver (the XIP ROM is readable by every process).
extern "C" unsigned gs_kd_rom_root(void) { return (unsigned)UserSvr::RomRootDirectoryAddress(); }
extern "C" unsigned gs_kd_rom_header(void) { return (unsigned)UserSvr::RomHeaderAddress(); }
extern "C" void gs_kd_peek(unsigned aAddr, void* aDst, int aLen) { Mem::Copy(aDst, (const TAny*)aAddr, aLen); }
