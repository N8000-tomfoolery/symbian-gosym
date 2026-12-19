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

// ---- any driver's channel (gosym/symbian/kdriver LogicalChannel): RBusLogicalChannel with raw arguments ----
// The arguments are words: numbers, or addresses of descriptors and buffers that Go builds in its own memory and
// keeps alive while the driver may use them. DoRequest's TRequestStatus is a slot of symrt.cpp's request table
// (GsReqStart): Go polls it and the event wait accounts for its signal, so a goroutine that waits lets the others run.

TInt GsReqStart(TRequestStatus*& aStatus);   // symrt.cpp

class RGsLogicalChannel : public RBusLogicalChannel
	{
public:
	TInt Create(const TDesC& aDevice, const TVersion& aVer, TInt aUnit, const TDesC8* aInfo)
		{ return DoCreate(aDevice, aVer, aUnit, NULL, aInfo, EOwnerThread); }
	TInt Control(TInt aFn, TAny* a1, TAny* a2) { return DoControl(aFn, a1, a2); }
	void Request(TInt aReqNo, TRequestStatus& aStatus, TAny* a1, TAny* a2) { DoRequest(aReqNo, aStatus, a1, a2); }
	void Cancel(TUint aMask) { DoCancel(aMask); }
	};

static const TInt KMaxLogical = 16;
static RGsLogicalChannel gLogical[KMaxLogical];
static TBool gLogicalUsed[KMaxLogical];

static TBool LogicalValid(TInt aHandle) { return aHandle >= 0 && aHandle < KMaxLogical && gLogicalUsed[aHandle]; }

// User::LoadPhysicalDevice: KErrAlreadyExists when it is loaded already.
extern "C" int gs_kd_load_pdd(const char* aFile, int aLen)
	{
	TBuf<KMaxFileName> file;
	if (aLen <= 0 || aLen > file.MaxLength())
		return KErrBadName;
	file.Copy(TPtrC8((const TUint8*)aFile, aLen));
	return User::LoadPhysicalDevice(file);
	}

// User::LoadLogicalDevice: KErrAlreadyExists when it is loaded already.
extern "C" int gs_kd_load_ldd(const char* aFile, int aLen)
	{
	TBuf<KMaxFileName> file;
	if (aLen <= 0 || aLen > file.MaxLength())
		return KErrBadName;
	file.Copy(TPtrC8((const TUint8*)aFile, aLen));
	return User::LoadLogicalDevice(file);
	}

// RBusLogicalChannel::DoCreate: a handle 0..15, or a Symbian error. aInfo NULL: no info descriptor.
extern "C" int gs_kd_create(const char* aDevice, int aLen, int aMajor, int aMinor, int aBuild, int aUnit,
	const void* aInfo, int aInfoLen)
	{
	TInt h = 0;
	while (h < KMaxLogical && gLogicalUsed[h])
		h++;
	if (h == KMaxLogical)
		return KErrOverflow;
	TBuf<KMaxKernelName> dev;
	if (aLen <= 0 || aLen > dev.MaxLength())
		return KErrBadName;
	dev.Copy(TPtrC8((const TUint8*)aDevice, aLen));
	TPtrC8 info((const TUint8*)aInfo, aInfoLen);
	TInt r = gLogical[h].Create(dev, TVersion(aMajor, aMinor, aBuild), aUnit, aInfo ? &info : NULL);
	if (r != KErrNone)
		return r;
	gLogicalUsed[h] = ETrue;
	return h;
	}

extern "C" int gs_kd_control(int aHandle, int aFn, unsigned a1, unsigned a2)
	{
	if (!LogicalValid(aHandle))
		return KErrBadHandle;
	return gLogical[aHandle].Control(aFn, (TAny*)a1, (TAny*)a2);
	}

// RBusLogicalChannel::DoRequest: a request id of symrt's table (gs_req_poll, gs_req_release), or a Symbian error.
extern "C" int gs_kd_request(int aHandle, int aReqNo, unsigned a1, unsigned a2)
	{
	if (!LogicalValid(aHandle))
		return KErrBadHandle;
	TRequestStatus* st = NULL;
	TInt id = GsReqStart(st);
	if (id < 0)
		return id;
	gLogical[aHandle].Request(aReqNo, *st, (TAny*)a1, (TAny*)a2);
	return id;
	}

extern "C" void gs_kd_cancel(int aHandle, unsigned aMask)
	{
	if (LogicalValid(aHandle))
		gLogical[aHandle].Cancel(aMask);
	}

extern "C" void gs_kd_close_logical(int aHandle)
	{
	if (LogicalValid(aHandle))
		{
		gLogical[aHandle].Close();
		gLogicalUsed[aHandle] = EFalse;
		}
	}
