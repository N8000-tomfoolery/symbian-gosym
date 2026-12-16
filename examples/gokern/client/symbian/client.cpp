// gokernc: the channel to a gosym kernel driver (runtime/kernel/gokern.h), for client_native.go.
#include <e32std.h>
#include "gokern.h"

static RGoKern gChan;
static TBool gOpen;

extern "C" int gkc_open(const char* aName, int aLen)
	{
	if (gOpen)
		return KErrNone;
	TBuf<32> name;
	name.Copy(TPtrC8((const TUint8*)aName, aLen));
	TInt r = gChan.Open(name);
	if (r == KErrNone)
		gOpen = ETrue;
	return r;
	}

extern "C" int gkc_call(int aFunction, const void* aIn, int aInLen, void* aOut, int aOutMax, int* aOutLen)
	{
	TPtrC8 in((const TUint8*)aIn, aInLen);
	TPtr8 out((TUint8*)aOut, 0, aOutMax);
	TInt r = gChan.Call(aFunction, in, out);
	*aOutLen = out.Length();
	return r;
	}

// UserSvr::HalFunction with the driver's descriptor contract (kernel.ServeHAL on the Go side).
#include <e32svr.h>
extern "C" int gkc_hal(int aGroup, int aFunction, const void* aIn, int aInLen, void* aOut, int aOutMax, int* aOutLen)
	{
	TPtrC8 in((const TUint8*)aIn, aInLen);
	TPtr8 out((TUint8*)aOut, 0, aOutMax);
	TInt r = UserSvr::HalFunction(aGroup, aFunction, (TAny*)&in, (TAny*)&out);
	*aOutLen = out.Length();
	return r;
	}

// The ROM header's address and a plain user-side read of ROM (every process can read the XIP ROM).
extern "C" unsigned gkc_rom_header(void) { return (unsigned)UserSvr::RomHeaderAddress(); }
extern "C" void gkc_peek(unsigned aAddr, void* aDst, int aLen) { Mem::Copy(aDst, (const TAny*)aAddr, aLen); }
